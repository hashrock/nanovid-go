package editor

import (
	"math"

	"github.com/hashrock/nanovid-go/model"
)

// Levels はタイムラインの音の大きさ。短い窓ごとの RMS（線形、0…1）を並べたもの。
type Levels struct {
	Origin float64 // 最初の窓が始まる時刻（秒、タイムライン上）
	Window float64 // 窓ひとつの長さ（秒）
	RMS    []float32
}

// SilenceOptions は無音の見つけ方。
type SilenceOptions struct {
	ThresholdDB    float64 // これより小さい音を無音とみなす（dBFS）
	MinimumSilence float64 // これより短い無音は、息継ぎや話の間として残す
	Padding        float64 // 声の頭と尻が欠けないよう、無音の両端に残す長さ
}

var (
	// Gentle は長い間だけを抜く。
	Gentle = SilenceOptions{ThresholdDB: -40, MinimumSilence: 1.0, Padding: 0.25}
	// Standard はふつう。
	Standard = SilenceOptions{ThresholdDB: -40, MinimumSilence: 0.5, Padding: 0.15}
	// Tight は短い間も抜いて、テンポよく詰める。
	Tight = SilenceOptions{ThresholdDB: -40, MinimumSilence: 0.3, Padding: 0.08}
)

// SilentRanges は無音の区間を昇順で返す。両端に Padding を残す。
// ただしタイムラインの頭と尻の無音は声に接していないので、まるごと返す。
func SilentRanges(l Levels, o SilenceOptions) []model.Range {
	threshold := float32(math.Pow(10, o.ThresholdDB/20))
	n := len(l.RMS)
	var out []model.Range
	run := -1
	for i := 0; i <= n; i++ {
		if i < n && l.RMS[i] < threshold {
			if run < 0 {
				run = i
			}
			continue
		}
		if run < 0 {
			continue
		}
		start := run
		run = -1
		if float64(i-start)*l.Window < o.MinimumSilence-1e-9 {
			continue
		}
		lead, trail := o.Padding, o.Padding
		if start == 0 {
			lead = 0
		}
		if i == n {
			trail = 0
		}
		lo := l.Origin + float64(start)*l.Window + lead
		hi := l.Origin + float64(i)*l.Window - trail
		if hi-lo > 1e-6 {
			out = append(out, model.Range{Start: lo, End: hi})
		}
	}
	return out
}

// SilenceCuts は実際に抜く範囲。コマ境界にそろえ、書き出す範囲の外には手を出さない。
func SilenceCuts(l Levels, o SilenceOptions, p *model.Project) []model.Range {
	var out []model.Range
	for _, r := range SilentRanges(l, o) {
		lo := p.Canvas.Snap(max(r.Start, p.OutputStart()))
		hi := p.Canvas.Snap(min(r.End, p.OutputEnd()))
		if hi-lo > 1e-6 {
			out = append(out, model.Range{Start: lo, End: hi})
		}
	}
	return model.MergeRanges(out)
}
