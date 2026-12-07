package render

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/hashrock/nanovid-go/model"
)

// textLayer はテンプレートと props から決まる、テキストクリップ 1 本の絵。
// 中身はクリップの間変わらないので、組み版は New で一度だけする。
//
// 座標はキャンバス座標（左上原点）。クリップの変形は描くときに掛ける。
type textLayer struct {
	nodes []paintNode
	// Ink は実際に色が乗る範囲（縁取り・影は含まない）。検査で使う。
	Ink model.Rect
}

type paintNode struct {
	opacity float64

	// 文字。組んだ版を描く関数（版の型は MyGo の内部パッケージなので名前で持てない）。
	text func(p *ui.Painter)

	// 板
	rect   model.Rect
	fill   model.Color
	radius float64
}

// fontWeight は NSFont.Weight（-1…1）を CSS の太さ（100…900）へ。
// NSFont の regular が 0、medium 0.23、semibold 0.3、bold 0.4、heavy 0.56、black 0.62。
func fontWeight(w float64) int {
	switch {
	case w <= -0.7:
		return 100
	case w <= -0.5:
		return 200
	case w <= -0.2:
		return 300
	case w < 0.15:
		return 400
	case w < 0.27:
		return 500
	case w < 0.35:
		return 600
	case w < 0.48:
		return 700
	case w < 0.6:
		return 800
	}
	return 900
}

// newTextLayer は組み版をする。描くものが無ければ nil。
//
// Swift 版の TextRasterizer と同じ手順: まず文字のノードを組んで実測し、
// それから板（fitToNodeID があれば文字の実測範囲に余白を足して囲む）を決める。
func newTextLayer(t model.TextTemplate, props map[string]model.PropValue, canvas model.Size) *textLayer {
	type measured struct {
		node   paintNode
		ink    model.Rect
		hidden bool
	}
	texts := map[string]measured{}
	for _, n := range t.Nodes {
		if n.IsHidden || n.Kind.Text == nil {
			continue
		}
		spec := n.Kind.Text
		v, ok := spec.Text.Resolve(props)
		if !ok || v.DisplayText() == "" {
			continue
		}
		size := spec.Font.PointSize(canvas)
		align := s.Center
		switch spec.Align {
		case model.AlignLeft:
			align = s.Start
		case model.AlignRight:
			align = s.End
		}
		base := s.Of(
			s.FontSize(float32(size)),
			s.FontWeight(fontWeight(spec.Font.Weight)),
			// CoreText の行送りは書体の高さ＋lineSpacing。MyGo は文字の大きさの倍数で持つので近似する。
			s.LineHeight(float32(1.2+spec.LineSpacing)),
		)
		if spec.Font.Name != "" {
			base = s.Of(base, s.Font(spec.Font.Name))
		}
		var deco []s.Attr
		if spec.StrokeWidth > 0 {
			// Swift 版は字の外へ strokeWidth×大きさ だけはみ出す縁を描く。
			// TextStroke は半分が外へ出るので倍にする。
			deco = append(deco, ui.TextStroke(float32(2*spec.StrokeWidth*size), color(spec.StrokeColor.ColorOr(props, model.Black), n.Opacity)))
		}
		if spec.ShadowRadius > 0 {
			sc := spec.ShadowColor.ColorOr(props, model.Black)
			deco = append(deco, ui.TextShadow(
				float32(spec.ShadowOffset.X*canvas.H), float32(spec.ShadowOffset.Y*canvas.H),
				float32(spec.ShadowRadius*canvas.H), color(sc, n.Opacity)))
		}
		spans := []ui.Span{{Text: v.DisplayText(), Style: s.Of(deco...)}}
		fg := color(spec.Color.ColorOr(props, model.White), n.Opacity)
		wrap := n.Frame.Width * canvas.W
		l := ui.ShapeRichTextWith(spans, base, ui.TextShape{Width: float32(wrap), Align: align})
		box := n.Frame.Rect(canvas, float64(l.Height))

		// 実際に文字が乗る範囲。行の箱（揃えを含む）を合わせたもの。
		var ink model.Rect
		for _, line := range l.Lines {
			ink = ink.Union(model.Rect{X: box.X + float64(line.X), Y: box.Y + float64(line.Y), W: float64(line.Width), H: float64(line.Height)})
		}
		texts[n.ID] = measured{
			node: paintNode{opacity: n.Opacity, text: func(p *ui.Painter) {
				p.TextSpans(l, spans, float32(box.X), float32(box.Y), fg)
			}},
			ink: ink,
		}
	}

	out := &textLayer{}
	for _, n := range t.Nodes {
		if n.IsHidden {
			continue
		}
		switch {
		case n.Kind.Text != nil:
			m, ok := texts[n.ID]
			if !ok {
				continue
			}
			out.nodes = append(out.nodes, m.node)
			out.Ink = out.Ink.Union(m.ink)
		case n.Kind.Rect != nil:
			spec := n.Kind.Rect
			rect := n.Frame.Rect(canvas, 0)
			if spec.FitToNodeID != nil {
				m, ok := texts[*spec.FitToNodeID]
				if !ok {
					continue // 追従先の文字が空なら板も出さない
				}
				rect = m.ink.Inset(-spec.Padding.X*canvas.H, -spec.Padding.Y*canvas.H)
			}
			fill := spec.Fill.ColorOr(props, model.Clear)
			if fill.A <= 0 {
				continue
			}
			out.nodes = append(out.nodes, paintNode{opacity: n.Opacity, rect: rect, fill: fill,
				radius: min(spec.CornerRadius*canvas.H, min(rect.W, rect.H)/2)})
			out.Ink = out.Ink.Union(rect)
		}
	}
	if len(out.nodes) == 0 {
		return nil
	}
	return out
}

func (t *textLayer) paint(p *ui.Painter) {
	for _, n := range t.nodes {
		if n.text != nil {
			n.text(p)
			continue
		}
		p.Fill(uiRect(n.rect), color(n.fill, n.opacity), float32(n.radius))
	}
}
