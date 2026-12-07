package preview

import (
	"image/png"
	"os"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// NANOVID_SHOT に PNG のパスを渡すと、画面全体を描いて書き出す（見た目の確認用）。
func TestScreenshot(t *testing.T) {
	out := os.Getenv("NANOVID_SHOT")
	if out == "" {
		t.Skip("NANOVID_SHOT が無い")
	}
	p := samplePreview(t)
	tt := ui.NewTester(p.View, 1280, 800)
	p.Seek(82)
	for range 20 {
		tt.Advance(50 * time.Millisecond)
	}
	f, err := os.Create(out)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, tt.Image()); err != nil {
		t.Fatal(err)
	}
}
