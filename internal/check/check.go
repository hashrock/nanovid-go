// Package check は描いた絵を確かめる道具。CLI と go test の両方から使う。
package check

import (
	"context"
	"fmt"
	"image"
	"strings"
	"time"

	mrender "github.com/egoist/mygo/plugins/render"
	"github.com/egoist/mygo/ui/video"

	"github.com/hashrock/nanovid-go/render"
)

// Compare は 2 枚の差。mean は成分ごとの差の平均（0…255）、changed は
// はっきり違う（どれかの成分が 16 より離れた）画素の割合。diff は違う画素を赤くした絵。
func Compare(a, b *image.RGBA) (mean, changed float64, diff *image.RGBA) {
	r := a.Bounds().Intersect(b.Bounds())
	diff = image.NewRGBA(r)
	var sum, n, bad int
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			pa, pb := a.PixOffset(x, y), b.PixOffset(x, y)
			worst := 0
			for c := range 4 {
				d := int(a.Pix[pa+c]) - int(b.Pix[pb+c])
				if d < 0 {
					d = -d
				}
				sum += d
				worst = max(worst, d)
			}
			n += 4
			po := diff.PixOffset(x, y)
			if worst > 16 {
				bad++
				diff.Pix[po], diff.Pix[po+3] = 255, 255
			} else {
				g := a.Pix[pa]/4 + a.Pix[pa+1]/4 + a.Pix[pa+2]/4
				diff.Pix[po], diff.Pix[po+1], diff.Pix[po+2], diff.Pix[po+3] = g, g, g, 255
			}
		}
	}
	if n == 0 {
		return 0, 0, diff
	}
	return float64(sum) / float64(n), float64(bad) / float64(n/4), diff
}

// RoundTrip は書き出した動画を読み戻して、1 コマずつ描いた絵と比べた結果。
type RoundTrip struct {
	Movie string `json:"movie"`
	// SizeOK は大きさとコマ数が計画どおりか。
	SizeOK  bool             `json:"sizeOK"`
	Size    string           `json:"size"`
	Entries []RoundTripFrame `json:"entries"`
	OK      bool             `json:"ok"`
}

// RoundTripFrame は 1 コマの比較。
type RoundTripFrame struct {
	Frame   int     `json:"frame"`
	Time    float64 `json:"time"`
	Mean    float64 `json:"meanDifference"`
	Changed float64 `json:"changedFraction"`
	// Neighbor は読み戻したコマと、1 つ後（最後のコマでは 1 つ前）を描いた絵との差。
	// 自分のコマとの差がこれより小さくなければ、1 コマずれていても見分けられていない。
	Neighbor *float64 `json:"neighborChangedFraction,omitempty"`
	OK       bool     `json:"ok"`
	// Still と Back は描いた絵と読み戻した絵。違うときに書き出すのに使う。
	Still, Back, Diff *image.RGBA `json:"-"`
}

// Verify は動画を movie に書き出し、最初・区間ごとの真ん中・最後のコマを読み戻して比べる。
// 符号化の劣化があるので、差の平均が maxMean 以下で、隣のコマより自分のコマに近ければよしとする。
func Verify(ctx context.Context, r *render.Renderer, movie string, maxMean float64, o mrender.Options) (*RoundTrip, error) {
	pl := r.Plan
	o.ConstantFrameRate = true
	if o.Bitrate == 0 {
		o.Bitrate = 40_000_000
	}
	if err := r.Video(ctx, movie, o); err != nil {
		return nil, err
	}
	rd, err := video.NewReader(movie, video.ReaderOptions{})
	if err != nil {
		return nil, err
	}
	defer rd.Close()

	res := &RoundTrip{Movie: movie, OK: true}
	w, h := rd.Size()
	got := int(rd.Duration().Seconds()*float64(pl.Canvas.FPS) + 0.5)
	res.Size = fmt.Sprintf("%dx%d %d コマ（計画 %dx%d %d コマ）", w, h, got, pl.Canvas.Width, pl.Canvas.Height, pl.Frames)
	res.SizeOK = w == pl.Canvas.Width && h == pl.Canvas.Height && got == pl.Frames
	res.OK = res.SizeOK

	frames := append([]int{0}, pl.SegmentMidpoints()...)
	frames = append(frames, pl.Frames-1)
	comp := r.Composition()
	for _, i := range frames {
		still, err := mrender.Still(comp, i, mrender.Options{})
		if err != nil {
			return nil, err
		}
		// コマの真ん中の時刻で読むと、境界の丸めに左右されない。
		yuv, _, err := rd.Frame(time.Duration((float64(i) + 0.5) / float64(pl.Canvas.FPS) * float64(time.Second)))
		if err != nil {
			return nil, fmt.Errorf("コマ %d を読み戻せない: %w", i, err)
		}
		back := render.YUVToRGBA(yuv)
		mean, changed, diff := Compare(still, back)
		e := RoundTripFrame{Frame: i, Time: pl.Time(i), Mean: mean, Changed: changed, OK: mean <= maxMean, Still: still, Back: back, Diff: diff}
		if n := neighbor(i, pl.Frames); n >= 0 {
			other, err := mrender.Still(comp, n, mrender.Options{})
			if err != nil {
				return nil, err
			}
			_, nc, _ := Compare(other, back)
			e.Neighbor = &nc
			// 隣と絵が違うのに、自分との差のほうが大きいなら、ずれている。
			if nc > 0.0005 && changed >= nc {
				e.OK = false
			}
		}
		res.OK = res.OK && e.OK
		res.Entries = append(res.Entries, e)
	}
	return res, nil
}

// neighbor は比べる隣のコマ。1 つ後、最後のコマなら 1 つ前。1 コマしか無ければ -1。
func neighbor(i, frames int) int {
	switch {
	case i+1 < frames:
		return i + 1
	case i > 0:
		return i - 1
	}
	return -1
}

// AppReads は ui.Tester の Untracked などが返す場所から、MyGo 自身のコードのものを除く。
// MyGo v1.0.0-beta.5（#3017）から、plugins/render が 1 コマを描くときに Context.Theme を
// バインディングの外で読むのが報告に入る。これはアプリのコードではないので見ない。
func AppReads(at []string) []string {
	var out []string
	for _, a := range at {
		if !strings.Contains(a, "/github.com/egoist/mygo@") {
			out = append(out, a)
		}
	}
	return out
}
