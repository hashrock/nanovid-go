// Package timeline はプロジェクトを「どのコマに何が見え、何が鳴るか」へ落とす。
//
// 描画にも OS にも触らない純粋な計算だけを置く。レンダラはここが決めた
// レイヤーとコマ番号だけを見て描く。検査（CLI の report.json）もここを使うので、
// 描いた絵と説明が食い違わない。
package timeline

import (
	"math"
	"slices"

	"github.com/hashrock/nanovid-go/model"
)

// LayerKind はレイヤーの中身の種類。
type LayerKind string

const (
	KindVideo LayerKind = "video"
	KindImage LayerKind = "image"
	KindText  LayerKind = "text"
)

// Layer はタイムラインに見えるひとつのクリップ。
//
// 時刻はタイムラインのコマ番号（0 秒が 0）。[Start, End) の半開区間で、
// End のコマには見えない。
type Layer struct {
	Kind  LayerKind
	Clip  model.Clip
	Track int // Project.Tracks の添字
	// Z は重なり順。小さいほど背面。トラックの順（先頭が最背面）、同じトラックでは始まりの順。
	Z          int
	Start, End int
	// 映像・画像の素材。テキストでは nil。
	Asset *model.Asset
	// テキストのテンプレート。映像・画像では nil。
	Template *model.TextTemplate
}

// Sound はタイムラインで鳴るひとつのクリップの音。
type Sound struct {
	Clip  model.Clip
	Track int
	Asset *model.Asset
	// Start, End はタイムラインのコマ番号。[Start, End)。
	Start, End int
}

// Skipped は置いてあるのに描かない・鳴らさないクリップと、その理由。
type Skipped struct {
	ClipID string `json:"clipID"`
	Name   string `json:"name"`
	Reason string `json:"reason"`
}

// Plan はプロジェクトを書き出す範囲で切り、コマ単位に落としたもの。
type Plan struct {
	Project model.Project // 書き出す範囲で切ったもの
	Canvas  model.Canvas
	// First は書き出す最初のコマ（タイムラインのコマ番号）、Frames はコマ数。
	// 出力の i コマ目はタイムラインの First+i コマ目。
	First, Frames int
	// Layers は Z の昇順。
	Layers  []Layer
	Sounds  []Sound
	Skipped []Skipped
}

// Build は計画を立てる。素材のファイルがあるかどうかは見ない（それはレンダラの仕事）。
func Build(p model.Project) *Plan {
	cropped := p.CroppedToOutputRange()
	c := p.Canvas
	pl := &Plan{
		Project: cropped,
		Canvas:  c,
		First:   c.FrameIndex(p.OutputStart()),
	}
	pl.Frames = max(0, c.FrameIndex(p.OutputEnd())-pl.First)

	skip := func(clip model.Clip, reason string) {
		pl.Skipped = append(pl.Skipped, Skipped{ClipID: clip.ID, Name: clip.Name, Reason: reason})
	}

	z := 0
	for ti := range cropped.Tracks {
		track := &cropped.Tracks[ti]
		clips := slices.Clone(track.Clips)
		slices.SortStableFunc(clips, func(a, b model.Clip) int { return cmpFloat(a.Start, b.Start) })
		for _, clip := range clips {
			z++
			start, end := c.FrameIndex(clip.Start), c.FrameIndex(clip.End())
			if end <= start {
				skip(clip, "長さが 1 コマに満たない")
				continue
			}
			visual := track.Kind == model.TrackVideo && !track.IsHidden
			switch {
			case clip.Content.Text != nil:
				if !visual {
					continue
				}
				t := cropped.Template(clip.Content.Text.TemplateID)
				if t == nil {
					skip(clip, "テンプレートが見つからない")
					continue
				}
				pl.Layers = append(pl.Layers, Layer{Kind: KindText, Clip: clip, Track: ti, Z: z, Start: start, End: end, Template: t})

			case clip.Content.Media != nil:
				a := cropped.Asset(clip.Content.Media.AssetID)
				if a == nil {
					skip(clip, "素材が見つからない")
					continue
				}
				if visual && (a.Kind == model.AssetImage || (a.Kind == model.AssetVideo && a.HasVideo)) {
					kind := KindVideo
					if a.Kind == model.AssetImage {
						kind = KindImage
					}
					pl.Layers = append(pl.Layers, Layer{Kind: kind, Clip: clip, Track: ti, Z: z, Start: start, End: end, Asset: a})
				}
				// 映像トラックに置いたクリップの音もそのまま鳴らす。
				if a.Kind != model.AssetImage && a.HasAudio && !track.IsMuted && clip.Volume > 0 {
					pl.Sounds = append(pl.Sounds, Sound{Clip: clip, Track: ti, Asset: a, Start: start, End: end})
				}
			}
		}
	}
	return pl
}

// TimelineFrame は出力の i コマ目が、タイムラインの何コマ目か。
func (pl *Plan) TimelineFrame(i int) int { return pl.First + i }

// Time は出力の i コマ目の、タイムライン上の時刻（秒）。
func (pl *Plan) Time(i int) float64 { return pl.Canvas.FrameTime(pl.First + i) }

// OutputFrame は時刻（タイムライン上の秒）を出力のコマ番号へ。範囲の外は端へ寄せる。
// 終わりちょうどやその先は最後のコマになる。
func (pl *Plan) OutputFrame(seconds float64) int {
	if pl.Frames == 0 {
		return 0
	}
	f := int(math.Floor(seconds*float64(pl.Canvas.FPS)+1e-6)) - pl.First
	return max(0, min(pl.Frames-1, f))
}

// Visible は出力の i コマ目に見えるレイヤー。背面から前面の順。
func (pl *Plan) Visible(i int) []Layer {
	f := pl.TimelineFrame(i)
	var out []Layer
	for _, l := range pl.Layers {
		if l.Start <= f && f < l.End {
			out = append(out, l)
		}
	}
	return out
}

// Segments は出力を「見えるレイヤーの組み合わせが変わらない区間」に割った、
// 各区間の始まりのコマ番号（出力の）。先頭は必ず 0。
func (pl *Plan) Segments() []int {
	if pl.Frames == 0 {
		return nil
	}
	cuts := []int{0}
	for _, l := range pl.Layers {
		for _, f := range []int{l.Start - pl.First, l.End - pl.First} {
			if f > 0 && f < pl.Frames {
				cuts = append(cuts, f)
			}
		}
	}
	slices.Sort(cuts)
	return slices.Compact(cuts)
}

// SegmentMidpoints は各区間の真ん中のコマ。検査で「区間ごとに 1 枚」描くのに使う。
func (pl *Plan) SegmentMidpoints() []int {
	starts := pl.Segments()
	out := make([]int, len(starts))
	for k, s := range starts {
		end := pl.Frames
		if k+1 < len(starts) {
			end = starts[k+1]
		}
		out[k] = s + (end-s-1)/2
	}
	return out
}

// Alpha はレイヤーの、出力の i コマ目での不透明度（フェード込み）。
func (pl *Plan) Alpha(l Layer, i int) float64 {
	return l.Clip.EffectiveOpacity(pl.Time(i))
}

// SourceTime は映像レイヤーの、出力の i コマ目で見せる素材の時刻（秒）。
func (pl *Plan) SourceTime(l Layer, i int) float64 {
	m := l.Clip.Content.Media
	if m == nil {
		return 0
	}
	return m.SourceStart + pl.Canvas.FrameTime(pl.TimelineFrame(i)-l.Start)
}

func cmpFloat(a, b float64) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}
