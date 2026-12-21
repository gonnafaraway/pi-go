package execution

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/gonnafaraway/pi-go/internal/transport/pienv"
)

func TestWindowAccounting(t *testing.T) {
	for _, key := range []string{"TMP", "TEMP", "TMPDIR"} {
		t.Setenv(key, t.TempDir())
	}
	var counts pienv.Omitted
	var after, full strings.Builder
	var skipped int
	sink := outputSink{
		spill:  &spillOptions{AfterBytes: 500, AfterLines: 10},
		window: &windowOptions{MaxBytes: 10, MaxLines: 2, MinIntervalMS: 60000},
		next:   time.Now().Add(time.Minute),
	}
	sink.send = func(frame pienv.Frame) error {
		var meta struct{ Skipped *pienv.Omitted }
		if err := json.Unmarshal(frame.JSON, &meta); err != nil {
			return err
		}
		if meta.Skipped != nil {
			skipped++
			after.Reset()
			counts.Bytes += meta.Skipped.Bytes
			counts.Newlines += meta.Skipped.Newlines
		}
		if !utf8.Valid(frame.Data) {
			t.Error("invalid UTF-8")
		}
		counts.Bytes += uint64(len(frame.Data))
		counts.Newlines += uint64(bytes.Count(frame.Data, []byte{'\n'}))
		after.Write(frame.Data)
		return nil
	}
	out := &output{sink: &sink, stream: "stdout"}
	errOut := &output{sink: &sink, stream: "stderr"}
	for i := range 500 {
		text := fmt.Sprintf("line %d é😀\n", i)
		full.WriteString(text)
		stream := out
		if i%7 == 0 {
			stream = errOut
		}
		for _, part := range []string{text[:len(text)-3], text[len(text)-3:]} {
			if _, err := stream.Write([]byte(part)); err != nil {
				t.Fatal(err)
			}
		}
	}
	sink.mu.Lock()
	sink.close()
	sink.mu.Unlock()
	if sink.err != nil || skipped == 0 || counts.Bytes != uint64(full.Len()) || counts.Newlines != 500 ||
		!strings.HasSuffix(full.String(), after.String()) ||
		after.Len() <= 10 && strings.Count(after.String(), "\n") <= 2 {
		t.Fatal(counts, after.String(), sink.err)
	}
	data, err := os.ReadFile(sink.path)
	if err != nil || string(data) != full.String() {
		t.Fatal(err, len(data))
	}
}

func TestSpillThresholdAndBinary(t *testing.T) {
	for _, key := range []string{"TMP", "TEMP", "TMPDIR"} {
		t.Setenv(key, t.TempDir())
	}
	sink := outputSink{spill: &spillOptions{AfterBytes: 4, AfterLines: 1}}
	sink.preserve([]byte{0xff, 'a', 'b', '\n'})
	if sink.path != "" {
		t.Fatal("spilled at threshold")
	}
	sink.preserve([]byte{'c'})
	sink.close()
	raw, err := os.ReadFile(sink.path)
	if err != nil || !bytes.Equal(raw, []byte{0xff, 'a', 'b', '\n', 'c'}) {
		t.Fatal(raw, err)
	}
}

func TestWindowKeepsStreams(t *testing.T) {
	var streams []string
	sink := outputSink{
		window: &windowOptions{MaxBytes: 1000, MaxLines: 1000},
		next:   time.Now().Add(time.Minute),
		send: func(f pienv.Frame) error {
			var event struct{ Stream string }
			if err := json.Unmarshal(f.JSON, &event); err != nil {
				return err
			}
			streams = append(streams, event.Stream)
			return nil
		},
	}
	for _, name := range []string{"stdout", "stderr", "stdout"} {
		if err := sink.push(name, []byte("x")); err != nil {
			t.Fatal(err)
		}
	}
	sink.close()
	if got := strings.Join(streams, ","); got != "stdout,stderr,stdout" {
		t.Fatal(got)
	}
}
