package render_test

import (
	"context"
	"image"
	"math"
	"os/exec"
	"path/filepath"
	"testing"

	mrender "github.com/egoist/mygo/plugins/render"

	"github.com/hashrock/nanovid-go/internal/check"
	"github.com/hashrock/nanovid-go/internal/sample"
	"github.com/hashrock/nanovid-go/model"
	"github.com/hashrock/nanovid-go/render"
)

// sampleRenderer は検査用のプロジェクトを作って開く。素材を作るのに ffmpeg が要る。
func sampleRenderer(t *testing.T) *render.Renderer {
	t.Helper()
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg が無いので素材を作れない")
	}
	path := filepath.Join(t.TempDir(), "sample.nanovid")
	if err := sample.Make(path); err != nil {
		t.Fatal(err)
	}
	p, base, err := model.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	r, err := render.New(p, base)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func still(t *testing.T, r *render.Renderer, i int) *image.RGBA {
	t.Helper()
	img, err := r.Still(i, mrender.Options{})
	if err != nil {
		t.Fatal(err)
	}
	return img
}

func px(img *image.RGBA, x, y int) (r, g, b int) {
	o := img.PixOffset(x, y)
	return int(img.Pix[o]), int(img.Pix[o+1]), int(img.Pix[o+2])
}

func TestSample(t *testing.T) {
	r := sampleRenderer(t)

	// 読めない素材は 1 本だけで、そのクリップは飛ばす。
	if len(r.Problems) != 1 || r.Problems[0].Name != "読めない素材" {
		t.Fatalf("problems: %+v", r.Problems)
	}

	t.Run("フェードインの頭は真っ黒", func(t *testing.T) {
		img := still(t, r, 0)
		if r, g, b := px(img, 960, 540); r+g+b > 6 {
			t.Errorf("中央が黒くない: %d %d %d", r, g, b)
		}
	})

	t.Run("字幕は中央に揃い、背景板が下を暗くする", func(t *testing.T) {
		var sub *render.LayerInfo
		for _, l := range r.Describe(22) {
			if l.Name == "字幕" {
				sub = &l
			}
		}
		if sub == nil {
			t.Fatal("字幕が無い")
		}
		if math.Abs(sub.Rect.MidX()-960) > 2 {
			t.Errorf("中央に揃っていない: %+v", sub.Rect)
		}
		if math.Abs(sub.Rect.MaxY()-0.88*1080-0.016*1080) > 2 {
			t.Errorf("下端が枠の y=0.88 に余白を足した所でない: %+v", sub.Rect)
		}
		img := still(t, r, 22)
		// 板の左の余白（文字の無い所）。下の映像（明るい色の帯）が 0.66 の黒で暗くなる。
		x, y := int(sub.Rect.X)+6, int(sub.Rect.MidY())
		if r, g, b := px(img, x, y); max(r, g, b) > 120 {
			t.Errorf("板が暗くしていない (%d,%d): %d %d %d", x, y, r, g, b)
		}
	})

	t.Run("画像は右上に半透明で置かれる", func(t *testing.T) {
		var badge *render.LayerInfo
		for _, l := range r.Describe(82) {
			if l.Name == "バッジ" {
				badge = &l
			}
		}
		if badge == nil || math.Abs(badge.Alpha-0.85) > 1e-9 {
			t.Fatalf("バッジ: %+v", badge)
		}
		img := still(t, r, 82)
		// 中心より少し上（三角の外）は丸の橙色に、下の映像が 15% 透ける。
		if r, g, b := px(img, int(badge.Rect.MidX()), int(badge.Rect.Y+badge.Rect.H*0.2)); r < 200 || b > 120 || g < 120 {
			t.Errorf("橙色でない: %d %d %d", r, g, b)
		}
	})

	t.Run("回転は Swift 版と同じく反時計回り", func(t *testing.T) {
		// 三角（右向き）の頂点は、反時計回りに 0.3 rad 回すと中心から右やや上に来る。
		var b render.LayerInfo
		for _, l := range r.Describe(82) {
			if l.Name == "バッジ" {
				b = l
			}
		}
		img := still(t, r, 82)
		rad := b.Rect.W / 2 * 0.98 * (200 - 28) / 200 // 塗りの丸のすぐ内側
		probe := func(angle float64) int {
			x := b.Rect.MidX() + rad*0.40*math.Cos(angle)
			y := b.Rect.MidY() - rad*0.40*math.Sin(angle)
			r, _, _ := px(img, int(x), int(y))
			return r
		}
		// 頂点の方向は暗い（三角）、逆向きに回した方向は橙色。
		if ccw, cw := probe(0.3), probe(-0.3); !(ccw < 120 && cw > 180) {
			t.Errorf("回転の向き: 反時計回りの側 R=%d、時計回りの側 R=%d", ccw, cw)
		}
	})

	t.Run("書き出した動画は 1 コマずつ描いた絵と同じ", func(t *testing.T) {
		res, err := check.Verify(context.Background(), r, filepath.Join(t.TempDir(), "out.mp4"), 4, mrender.Options{})
		if err != nil {
			t.Fatal(err)
		}
		if !res.SizeOK {
			t.Errorf("大きさか尺: %s", res.Size)
		}
		for _, e := range res.Entries {
			if !e.OK {
				n := -1.0
				if e.Neighbor != nil {
					n = *e.Neighbor
				}
				t.Errorf("コマ %d: 平均 %.2f 違う画素 %.4f 隣 %.4f", e.Frame, e.Mean, e.Changed, n)
			}
		}
	})
}
