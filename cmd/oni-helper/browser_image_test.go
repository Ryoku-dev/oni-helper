package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"os"
	"strings"
	"testing"
)

func imageMessage(t *testing.T) string {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 5, 5))); err != nil {
		t.Fatal(err)
	}
	// Exercise the larger frame limit. Only re-encoded pixels may reach the model.
	buf.Write(make([]byte, 1600<<10))
	return `{"type":"image","tab":4,"url":"https://example.org/private","title":"Private","data":"` + base64.StdEncoding.EncodeToString(buf.Bytes()) + `"}`
}

func TestBrowserImageNeedsExplicitSend(t *testing.T) {
	fake := newOniHelperFake(t)
	d, h := newOniHelperTest(t, true, fake)
	h.readText = func(bool) (string, error) { t.Fatal("read clipboard for image"); return "", nil }
	capable := true
	event := browserEvent(json.RawMessage(imageMessage(t)), &capable)
	if event == nil {
		t.Fatal("host dropped image")
	}
	// The full browser request is larger than the ordinary 2 MiB socket limit.
	testSocket(t, d)
	conn := testConnect(t)
	msg := fmt.Sprintf(`{"host":"chromium-%d","msg":%s}`, os.Getpid(), event)
	if err := json.NewEncoder(conn).Encode(request{ID: 1, Method: "oni.helper.browser", Args: json.RawMessage(msg)}); err != nil {
		t.Fatal(err)
	}
	var ack reply
	if err := json.NewDecoder(conn).Decode(&ack); err != nil || !ack.OK {
		t.Fatalf("image relay: %v %s", err, ack.Error)
	}
	f := oniHelperTopicFrame(t, h)
	data, _ := json.Marshal(f)
	if f.Surface != "composer" || !f.Selection.HasImage || bytes.Contains(data, []byte("iVBOR")) || f.Selection.URL != "" || f.Selection.Title != "" || f.Copied != "" || strings.Contains(fake.calls(), "helper run") {
		t.Fatal("expected a private, unsent attachment")
	}
	if _, err := oniHelperCall(t, d, "run", `{"prompt":"What?","imageSeq":2}`); err == nil {
		t.Fatal("accepted a different image")
	}
	if _, err := oniHelperCall(t, d, "run", `{"prompt":"What?","imageSeq":1}`); err != nil {
		t.Fatal(err)
	}
	got := fake.input(t, 0)
	if len(got.Images) != 1 || got.Images[0].Mime != "image/png" || !strings.HasPrefix(got.Images[0].Data, "iVBOR") || len(got.Images[0].Data) > 8192 || got.Context.Title != "" || got.Context.URL != "" {
		t.Fatal("expected just the prepared image")
	}
	h.dismiss()
	if _, err := oniHelperCall(t, d, "run", `{"prompt":"What?","imageSeq":1}`); err == nil {
		t.Fatal("reused a dismissed image")
	}
}

func TestBrowserImageGuards(t *testing.T) {
	newOniHelperFake(t)
	d, h := newOniHelperTest(t, true)
	msg := `{"host":"chromium-77","msg":` + imageMessage(t) + `}`
	for _, bad := range []string{strings.Replace(msg, `"image"`, `"page"`, 1), strings.Replace(msg, "https://example.org", "file://", 1)} {
		if _, err := oniHelperBrowser(t, d, 77, bad); err == nil {
			t.Fatal("accepted invalid browser message")
		}
	}
	if _, err := oniHelperBrowser(t, d, 77, `{"host":"chromium-77","msg":{"type":"image","tab":4,"url":"https://example.org","data":"invalid"}}`); err != nil || oniHelperTopicFrame(t, h).Notice == "" {
		t.Fatal("missing failure notice")
	}
	h.mu.Lock()
	h.settings.DisabledSites = []string{"example.org"}
	h.mu.Unlock()
	if _, err := oniHelperBrowser(t, d, 77, msg); err != nil || oniHelperTopicFrame(t, h).Seq != 0 {
		t.Fatal("ignored disabled site")
	}
	h.mu.Lock()
	h.settings.DisabledSites = nil
	h.mu.Unlock()
	if _, err := oniHelperBrowser(t, d, 77, msg); err != nil {
		t.Fatal(err)
	}
	if _, err := oniHelperCall(t, d, "run", `{"prompt":"Text only"}`); err != nil {
		t.Fatal(err)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.first.Images) != 0 {
		t.Fatal("included deselected attachment")
	}
}
