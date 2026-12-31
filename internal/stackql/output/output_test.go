package output //nolint:testpackage // do not care

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/stackql/psql-wire/pkg/sqldata"
	"github.com/stackql/stackql/internal/stackql/internal_data_transfer/internaldto"
	dto "github.com/stackql/stackql/internal/stackql/runtimeconfig"
)

type flushCountingWriter struct {
	b          bytes.Buffer
	flushCount int
}

func (w *flushCountingWriter) Write(p []byte) (int, error) {
	return w.b.Write(p)
}

func (w *flushCountingWriter) Flush() error {
	w.flushCount++
	return nil
}

func (w *flushCountingWriter) String() string {
	return w.b.String()
}

type errResultStream struct {
	err error
}

func (s *errResultStream) Read() (sqldata.ISQLResult, error) {
	return nil, s.err
}

func (s *errResultStream) GetColumns() []sqldata.ISQLColumn {
	return nil
}

func (s *errResultStream) Write(sqldata.ISQLResult) error {
	return nil
}

func (s *errResultStream) Close() error {
	return nil
}

func TestJSONLWriter_writeRows(t *testing.T) {
	var b bytes.Buffer
	w := &jsonlWriter{writer: &b, errWriter: &b}
	rows := []map[string]interface{}{
		{"k": "v1", "n": 1},
		{"k": "v2", "n": 2},
	}

	if err := w.writeRows(rows); err != nil {
		t.Fatalf("writeRows() error = %v", err)
	}

	out := strings.TrimSpace(b.String())
	lines := strings.Split(out, "\n")
	if len(lines) != 2 {
		t.Fatalf("expected 2 JSONL lines, got %d: %q", len(lines), out)
	}
	if !strings.Contains(lines[0], `"k":"v1"`) || !strings.Contains(lines[0], `"n":1`) {
		t.Fatalf("first line mismatch: %q", lines[0])
	}
	if !strings.Contains(lines[1], `"k":"v2"`) || !strings.Contains(lines[1], `"n":2`) {
		t.Fatalf("second line mismatch: %q", lines[1])
	}
}

func TestJSONLWriter_WriteError_Record(t *testing.T) {
	var out bytes.Buffer
	var errOut bytes.Buffer
	w := &jsonlWriter{writer: &out, errWriter: &errOut}

	if err := w.WriteError(errors.New("boom"), "record"); err != nil {
		t.Fatalf("WriteError() error = %v", err)
	}

	line := strings.TrimSpace(out.String())
	if !strings.Contains(line, `"error":"boom"`) {
		t.Fatalf("expected error record in JSONL output, got %q", line)
	}
	if errOut.Len() != 0 {
		t.Fatalf("expected no stderr output, got %q", errOut.String())
	}
}

func TestGetOutputWriter_JSONL(t *testing.T) {
	ctx := internaldto.OutputContext{RuntimeContext: dto.RuntimeCtx{OutputFormat: "jsonl"}}
	w, err := GetOutputWriter(&bytes.Buffer{}, &bytes.Buffer{}, ctx)
	if err != nil {
		t.Fatalf("GetOutputWriter() error = %v", err)
	}
	if _, ok := w.(*jsonlWriter); !ok {
		t.Fatalf("expected *jsonlWriter, got %T", w)
	}
}

func TestJSONLWriter_writeRows_EagerFlushPerRow(t *testing.T) {
	target := &flushCountingWriter{}
	w := &jsonlWriter{writer: target, errWriter: io.Discard}
	rows := []map[string]interface{}{
		{"k": "v1", "n": 1},
		{"k": "v2", "n": 2},
	}

	if err := w.writeRows(rows); err != nil {
		t.Fatalf("writeRows() error = %v", err)
	}

	if target.flushCount != len(rows) {
		t.Fatalf("expected flush count %d, got %d", len(rows), target.flushCount)
	}

	out := strings.TrimSpace(target.String())
	if got := len(strings.Split(out, "\n")); got != len(rows) {
		t.Fatalf("expected %d lines, got %d: %q", len(rows), got, out)
	}
}

func TestJSONLWriter_Write_PropagatesStreamError(t *testing.T) {
	w := &jsonlWriter{writer: &bytes.Buffer{}, errWriter: io.Discard}
	wantErr := errors.New("stream broke")

	err := w.Write(&errResultStream{err: wantErr})
	if !errors.Is(err, wantErr) {
		t.Fatalf("expected %v, got %v", wantErr, err)
	}
}

func newBatchResult(t *testing.T, start, count int) sqldata.ISQLResult {
	t.Helper()
	columns := []sqldata.ISQLColumn{
		sqldata.NewSQLColumn(sqldata.NewSQLTable(0, ""), "id", 0, 25, 1024, 0, "TextFormat"),
	}
	rows := make([]sqldata.ISQLRow, 0, count)
	for i := start; i < start+count; i++ {
		rows = append(rows, sqldata.NewSQLRow([]interface{}{fmt.Sprintf("row-%d", i)}))
	}
	return sqldata.NewSQLResult(columns, 0, 0, rows)
}

func TestJSONWriter_Write_MultipleBatchesIsOneArray(t *testing.T) {
	for _, batchSizes := range [][]int{{100}, {100, 1}, {100, 100, 50}} {
		stream := sqldata.NewChannelSQLResultStream(nil)
		total := 0
		go func(sizes []int) {
			start := 0
			for _, size := range sizes {
				stream.Write(newBatchResult(t, start, size)) //nolint:errcheck // channel write
				start += size
			}
			stream.Close() //nolint:errcheck // channel close
		}(batchSizes)
		for _, size := range batchSizes {
			total += size
		}

		var out bytes.Buffer
		w := newJSONWriter(&out, &out)
		if err := w.Write(stream); err != nil {
			t.Fatalf("batches %v: Write() error = %v", batchSizes, err)
		}

		var rows []map[string]interface{}
		if err := json.Unmarshal(out.Bytes(), &rows); err != nil {
			t.Fatalf("batches %v: output is not one JSON document: %v", batchSizes, err)
		}
		if len(rows) != total {
			t.Fatalf("batches %v: expected %d rows, got %d", batchSizes, total, len(rows))
		}
		if rows[0]["id"] != "row-0" || rows[total-1]["id"] != fmt.Sprintf("row-%d", total-1) {
			t.Fatalf("batches %v: rows out of order: first %v, last %v", batchSizes, rows[0], rows[total-1])
		}
	}
}

func TestJSONWriter_Write_RetainsCompletedRowsOnStreamFailure(t *testing.T) {
	failure := errors.New("continuation failed")
	batch := newBatchResult(t, 0, 2)
	stream := &partialTableStream{batch: batch, failure: failure}

	var out bytes.Buffer
	w := newJSONWriter(&out, io.Discard)
	if err := w.Write(stream); !errors.Is(err, failure) {
		t.Fatalf("expected %v, got %v", failure, err)
	}

	var rows []map[string]interface{}
	if err := json.Unmarshal(out.Bytes(), &rows); err != nil {
		t.Fatalf("partial output is not one JSON document: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("expected 2 partial rows, got %d: %v", len(rows), rows)
	}
	if rows[0]["id"] != "row-0" || rows[1]["id"] != "row-1" {
		t.Fatalf("partial rows were not retained in order: %v", rows)
	}
}

type recordTrackingWriter struct {
	records []string
	events  []string
}

func (w *recordTrackingWriter) Write(p []byte) (int, error) {
	w.records = append(w.records, string(p))
	w.events = append(w.events, "write")
	return len(p), nil
}

func (w *recordTrackingWriter) Flush() error {
	w.events = append(w.events, "flush")
	return nil
}

func TestOutputWritesCompleteRecordsAndFlushes(t *testing.T) {
	for _, tc := range []struct {
		name   string
		format string
		first  string
		second string
		want   []string
	}{
		{"json", "json", "row-0", "row-1", []string{`[{"id":"row-0"}`, `,{"id":"row-1"}`, "]"}},
		{"jsonl", "jsonl", "row-0", "row-1", []string{"{\"id\":\"row-0\"}\n", "{\"id\":\"row-1\"}\n"}},
		{"csv", "csv", "a\nb", "row-1", []string{"id\n", "\"a\nb\"\n", "row-1\n"}},
		{"text", "text", "row-0", "row-1", []string{"id\n", "row-0\n", "row-1\n"}},
		{"pptext", "pptext", "row-0", "row-1", []string{"id\n", "row-0\n", "row-1\n"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			target := &recordTrackingWriter{}
			writer, err := GetOutputWriter(target, io.Discard, internaldto.OutputContext{
				RuntimeContext: dto.RuntimeCtx{OutputFormat: tc.format, Delimiter: ","},
			})
			if err != nil {
				t.Fatal(err)
			}
			columns := newBatchResult(t, 0, 0).GetColumns()
			stream := &batchedStream{batches: []sqldata.ISQLResult{
				sqldata.NewSQLResult(columns, 1, 0, []sqldata.ISQLRow{sqldata.NewSQLRow([]interface{}{tc.first})}),
				sqldata.NewSQLResult(columns, 1, 0, []sqldata.ISQLRow{sqldata.NewSQLRow([]interface{}{tc.second})}),
			}}
			if err := writer.Write(stream); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(target.records, tc.want) {
				t.Fatalf("writes = %q, want %q", target.records, tc.want)
			}
			wantEvents := strings.Repeat("write flush ", len(tc.want))
			if strings.Join(target.events, " ")+" " != wantEvents {
				t.Fatalf("events = %v, want %s", target.events, wantEvents)
			}
		})
	}
}

type shortWriter struct{}

func (shortWriter) Write(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	return len(p) - 1, nil
}

type failingWriter struct {
	err error
}

func (w failingWriter) Write([]byte) (int, error) {
	return 0, w.err
}

func newWriterForFormat(t *testing.T, format string, out io.Writer, errOut io.Writer) IOutputWriter {
	t.Helper()
	w, err := GetOutputWriter(out, errOut, internaldto.OutputContext{
		RuntimeContext: dto.RuntimeCtx{OutputFormat: format},
	})
	if err != nil {
		t.Fatalf("GetOutputWriter(%q) error = %v", format, err)
	}
	return w
}

func TestGetOutputWriter_DefaultsAndUnknownFormat(t *testing.T) {
	var out bytes.Buffer
	w, err := GetOutputWriter(&out, nil, internaldto.OutputContext{
		RuntimeContext: dto.RuntimeCtx{OutputFormat: "json"},
	})
	if err != nil || w == nil {
		t.Fatalf("GetOutputWriter(nil errWriter) = (%v, %v), want non-nil writer and nil error", w, err)
	}
	if _, err := GetOutputWriter(&out, &out, internaldto.OutputContext{
		RuntimeContext: dto.RuntimeCtx{OutputFormat: "bogus"},
	}); err == nil {
		t.Fatal("GetOutputWriter(bogus) = nil error, want error")
	}
}

func TestWriteRecord_Errors(t *testing.T) {
	if err := writeRecord(shortWriter{}, []byte("abc")); !errors.Is(err, io.ErrShortWrite) {
		t.Fatalf("writeRecord(shortWriter) = %v, want io.ErrShortWrite", err)
	}
	writeErr := errors.New("disk full")
	if err := writeRecord(failingWriter{err: writeErr}, []byte("abc")); !errors.Is(err, writeErr) {
		t.Fatalf("writeRecord(failingWriter) = %v, want %v", err, writeErr)
	}
}

func TestWriters_WriteError_InlineAndStderr(t *testing.T) {
	boom := errors.New("boom")
	formats := []string{"json", "jsonl", "csv", "text", "pptext", "table"}

	for _, format := range formats {
		t.Run(format+"/inline", func(t *testing.T) {
			var out, errOut bytes.Buffer
			w := newWriterForFormat(t, format, &out, &errOut)
			if err := w.WriteError(boom, "record"); err != nil {
				t.Fatalf("WriteError(record) error = %v", err)
			}
			if !strings.Contains(out.String(), "boom") || errOut.Len() != 0 {
				t.Fatalf("out=%q errOut=%q, want boom in out only", out.String(), errOut.String())
			}
		})
		t.Run(format+"/stderr", func(t *testing.T) {
			var out, errOut bytes.Buffer
			w := newWriterForFormat(t, format, &out, &errOut)
			if err := w.WriteError(boom, stderrPressentationStr); err != nil {
				t.Fatalf("WriteError(stderr) error = %v", err)
			}
			if !strings.Contains(errOut.String(), "boom") || out.Len() != 0 {
				t.Fatalf("out=%q errOut=%q, want boom in errOut only", out.String(), errOut.String())
			}
		})
	}
}

func TestWriters_WriteError_PropagatesHeaderFailure(t *testing.T) {
	writeErr := errors.New("header write failed")
	for _, format := range []string{"csv", "text", "pptext"} {
		t.Run(format, func(t *testing.T) {
			w := newWriterForFormat(t, format, failingWriter{err: writeErr}, io.Discard)
			if err := w.WriteError(errors.New("boom"), "record"); !errors.Is(err, writeErr) {
				t.Fatalf("WriteError() = %v, want %v", err, writeErr)
			}
		})
	}
}

func TestJSONAndJSONL_MarshalErrors(t *testing.T) {
	badRows := []map[string]interface{}{{"ch": make(chan int)}}

	jw := &jsonWriter{writer: io.Discard, errWriter: io.Discard}
	if err := jw.writeRows(badRows); err == nil {
		t.Fatal("jsonWriter.writeRows(chan) = nil, want marshal error")
	}

	jlw := &jsonlWriter{writer: io.Discard, errWriter: io.Discard}
	if err := jlw.writeRows(badRows); err == nil {
		t.Fatal("jsonlWriter.writeRows(chan) = nil, want marshal error")
	}
}

func TestPrettyWriter_FormatsJSONField(t *testing.T) {
	var out bytes.Buffer
	w := newWriterForFormat(t, "pptext", &out, io.Discard)
	columns := newBatchResult(t, 0, 0).GetColumns()
	stream := &batchedStream{batches: []sqldata.ISQLResult{
		sqldata.NewSQLResult(columns, 1, 0, []sqldata.ISQLRow{sqldata.NewSQLRow([]interface{}{`{"a":1}`})}),
	}}
	if err := w.Write(stream); err != nil {
		t.Fatalf("prettyWriter.Write() error = %v", err)
	}
	if !strings.Contains(out.String(), `"a": 1`) {
		t.Fatalf("prettyWriter output = %q, want pretty-printed JSON", out.String())
	}
}
