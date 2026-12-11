package native

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestFrameRoundTrip(t *testing.T) {
	var buf bytes.Buffer
	in := Request{Action: "start"}
	if err := WriteFrame(&buf, in); err != nil {
		t.Fatalf("WriteFrame failed: %v", err)
	}
	raw := buf.Bytes()
	if len(raw) < 4 {
		t.Fatalf("expected length prefix")
	}
	length := binary.LittleEndian.Uint32(raw[:4])
	if int(length) != len(raw)-4 {
		t.Fatalf("length mismatch: header=%d body=%d", length, len(raw)-4)
	}

	got, err := ReadFrame(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("ReadFrame failed: %v", err)
	}
	if string(got) != `{"action":"start"}` {
		t.Fatalf("unexpected payload: %s", string(got))
	}
}

func TestReadFrameRejectsZeroLength(t *testing.T) {
	var buf [4]byte
	if _, err := ReadFrame(bytes.NewReader(buf[:])); err == nil {
		t.Fatalf("expected error on zero-length frame")
	}
}

func TestWriteAndClearActivePage(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("DSH_HOME", tmp)

	longText := strings.Repeat("a", 25000)
	if err := WriteActivePage(PageContext{
		Enabled: true,
		Title:   "Test Page",
		URL:     "https://example.com",
		Text:    longText,
	}); err != nil {
		t.Fatalf("WriteActivePage failed: %v", err)
	}

	p, err := ActivePagePath()
	if err != nil {
		t.Fatalf("ActivePagePath failed: %v", err)
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("ReadFile failed: %v", err)
	}
	var got PageContext
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("Unmarshal failed: %v", err)
	}
	if !got.Enabled || got.URL != "https://example.com" || len(got.Text) != 24000 {
		t.Fatalf("unexpected active page: enabled=%v url=%q textLen=%d", got.Enabled, got.URL, len(got.Text))
	}

	ClearActivePage()
	if _, err := os.Stat(p); !os.IsNotExist(err) {
		t.Fatalf("expected active-page.json removed")
	}
}
