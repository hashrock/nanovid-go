package studio

import (
	"fmt"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/hashrock/nanovid-go/internal/icons"

	"github.com/hashrock/nanovid-go/model"
)

// templateEditor はテロップのテンプレートを編集するダイアログ。下書きを編集し、
// 「保存」で 1 回の取り消しにまとめてプロジェクトへ入れる（props の key の変更は、
// ノードの参照と使っているクリップの上書き値へ付け替わる）。
type templateEditor struct {
	st    *Studio
	open  *ui.Signal[bool]
	draft model.TextTemplate
	// rev は下書きの値が変わったら進む。shape は並びや種類が変わって組み直すときに進む。
	rev, shape *ui.Signal[int]
	node       *ui.Signal[string] // 選んでいるノードの ID
}

func (st *Studio) newTemplateEditor() *templateEditor {
	return &templateEditor{st: st, open: ui.NewSignal(false), rev: ui.NewSignal(0), shape: ui.NewSignal(0), node: ui.NewSignal("")}
}

// Edit は id のテンプレートの編集を始める。
func (e *templateEditor) Edit(id string) {
	t := e.st.St.Project.Template(id)
	if t == nil {
		return
	}
	e.draft = t.Clone()
	sel := ""
	if n := len(e.draft.Nodes); n > 0 {
		sel = e.draft.Nodes[n-1].ID
	}
	e.node.Set(sel)
	e.shape.Set(e.shape.Peek() + 1)
	e.open.Set(true)
}

func (e *templateEditor) changed()  { e.rev.Set(e.rev.Peek() + 1) }
func (e *templateEditor) reshaped() { e.shape.Set(e.shape.Peek() + 1); e.changed() }

func (e *templateEditor) nodeIndex() int {
	id := e.node.Peek()
	return slices.IndexFunc(e.draft.Nodes, func(n model.TemplateNode) bool { return n.ID == id })
}

// dfield は下書きの値の欄。
func dfield[T comparable](e *templateEditor, get func() T, set func(v T)) *ui.Signal[T] {
	sig := ui.NewSignal(ui.Untrack(get))
	ui.Watch(func() T { e.rev.Get(); return get() }, func(v, _ T) { sig.Set(v) })
	ui.Watch(sig.Get, func(v, _ T) {
		if v != ui.Untrack(get) {
			set(v)
			e.changed()
		}
	})
	return sig
}

// View はダイアログ。
func (e *templateEditor) View() {
	ui.Dialog(e.open, func(panel ui.Element) {
		panel.Style(s.Width(1180), s.MaxWidth(s.Percent(96)), s.Height(720), s.MaxHeight(s.Percent(92)), s.Padding(16))
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Gap(10)).Children(func() {
			ui.Dynamic(func() {
				e.shape.Get()
				if !ui.Untrack(e.open.Get) {
					return
				}
				e.body()
			})
		})
	})
}

func (e *templateEditor) body() {
	S := e.st.St
	used := 0
	for _, t := range S.Project.Tracks {
		for _, c := range t.Clips {
			if c.Content.Text != nil && c.Content.Text.TemplateID == e.draft.ID {
				used++
			}
		}
	}
	name := dfield(e, func() string { return e.draft.Name }, func(v string) { e.draft.Name = v })
	ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Center)).Children(func() {
		ui.Text("テンプレート").Style(heading, s.MaxLines(1))
		ui.TextInput(name).Label("テンプレートの名前").Style(s.Width(260))
		ui.Textf("使用中: %d クリップ", used).Style(muted, s.MaxLines(1))
		ui.Spacer()
		ui.Button("キャンセル").OnClick(func() { e.open.Set(false) })
		ui.PrimaryButton("保存").OnClick(func() {
			S.UpsertTemplate(e.draft.Clone())
			e.open.Set(false)
		})
	})
	ui.Divider()
	ui.Row().Style(s.Grow(1), s.Width(s.Fill), s.Gap(12), s.Align(s.Stretch)).Children(func() {
		e.layers()
		ui.ScrollView().Style(s.Grow(1), s.MinWidth(380), s.Height(s.Fill)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(6), s.PaddingRight(8)).Children(e.nodeEditor)
		})
		ui.ScrollView().Style(s.Width(300), s.Height(s.Fill)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(6), s.PaddingRight(8)).Children(e.propsEditor)
		})
	})
}

// MARK: - レイヤー

func (e *templateEditor) layers() {
	ui.Column().Style(s.Width(200), s.Height(s.Fill), s.Gap(4)).Children(func() {
		ui.Text("レイヤー（上が前面）").Style(heading)
		for i := len(e.draft.Nodes) - 1; i >= 0; i-- {
			n := e.draft.Nodes[i]
			id := n.Name
			kind := "図形"
			if n.Kind.Text != nil {
				kind = "テキスト"
			}
			nid := n.ID
			ui.Button(fmt.Sprintf("%s（%s）", id, kind)).Style(s.Width(s.Fill), s.Dynamic(func() s.Attr {
				if e.node.Get() == nid {
					return s.Of(s.Background(s.Palette.Accent), s.TextColor(s.Hex("#ffffff")))
				}
				return s.Of()
			})).OnClick(func() { e.node.Set(nid); e.reshaped() })
		}
		ui.Row().Style(s.Gap(4), s.MarginTop(6), s.Wrap(true)).Children(func() {
			icons.Button(icons.Text, "テキスト").Label("＋テキスト").Tooltip("テキストを足す").OnClick(func() { e.addNode(true) })
			icons.Button(icons.Stop, "図形").Label("＋図形").Tooltip("図形を足す").OnClick(func() { e.addNode(false) })
		})
		ui.Row().Style(s.Gap(4), s.Wrap(true)).Children(func() {
			icons.IconButton(icons.Forward, "前へ").OnClick(func() { e.moveNode(1) })
			icons.IconButton(icons.Backward, "後ろへ").OnClick(func() { e.moveNode(-1) })
			icons.IconButton(icons.Trash, "消す").OnClick(e.removeNode)
		})
	})
}

func (e *templateEditor) addNode(text bool) {
	n := model.TemplateNode{ID: model.NewID(), Opacity: 1,
		Frame: model.RelFrame{X: 0.5, Y: 0.5, Width: 0.6, Height: 0.1, Anchor: model.AnchorCenter}}
	if text {
		n.Name = "テキスト"
		n.Kind = model.NodeKind{Text: &model.TextNodeSpec{
			Text: model.Literal(model.StringValue("テキスト")), Color: model.Literal(model.ColorValue(model.MustHex("#FFFFFF"))),
			Font: model.FontSpec{RelativeSize: 0.05}, Align: model.AlignCenter,
			StrokeColor: model.Literal(model.ColorValue(model.MustHex("#000000"))), ShadowColor: model.Literal(model.ColorValue(model.Color{A: 0.5})),
		}}
	} else {
		n.Name = "図形"
		n.Kind = model.NodeKind{Rect: &model.RectNodeSpec{Fill: model.Literal(model.ColorValue(model.Color{A: 0.6}))}}
	}
	e.draft.Nodes = append(e.draft.Nodes, n)
	e.node.Set(n.ID)
	e.reshaped()
}

func (e *templateEditor) moveNode(d int) {
	i := e.nodeIndex()
	j := i + d
	if i < 0 || j < 0 || j >= len(e.draft.Nodes) {
		return
	}
	e.draft.Nodes[i], e.draft.Nodes[j] = e.draft.Nodes[j], e.draft.Nodes[i]
	e.reshaped()
}

func (e *templateEditor) removeNode() {
	i := e.nodeIndex()
	if i < 0 {
		return
	}
	id := e.draft.Nodes[i].ID
	e.draft.Nodes = slices.Delete(e.draft.Nodes, i, i+1)
	for k := range e.draft.Nodes { // 消したノードに追従していた背景板は追従をやめる
		if r := e.draft.Nodes[k].Kind.Rect; r != nil && r.FitToNodeID != nil && *r.FitToNodeID == id {
			r.FitToNodeID = nil
		}
	}
	e.node.Set("")
	if n := len(e.draft.Nodes); n > 0 {
		e.node.Set(e.draft.Nodes[n-1].ID)
	}
	e.reshaped()
}

// MARK: - ノード

func (e *templateEditor) nodeEditor() {
	i := e.nodeIndex()
	if i < 0 {
		ui.Text("レイヤーを選んでください").Style(muted)
		return
	}
	n := func() *model.TemplateNode {
		if k := e.nodeIndex(); k >= 0 {
			return &e.draft.Nodes[k]
		}
		return &model.TemplateNode{Kind: model.NodeKind{Text: &model.TextNodeSpec{}, Rect: &model.RectNodeSpec{}}}
	}
	name := dfield(e, func() string { return n().Name }, func(v string) { n().Name = v })
	row("名前", func() { ui.TextInput(name).Label("レイヤーの名前").Style(s.Grow(1)) })
	hidden := dfield(e, func() bool { return n().IsHidden }, func(v bool) { n().IsHidden = v })
	ui.Switch(hidden, "隠す")
	op := dfield(e, func() float64 { return n().Opacity }, func(v float64) { n().Opacity = v })
	row("不透明度", func() { ui.Slider(op, 0, 1).Label("レイヤーの不透明度").Style(s.Grow(1)) })

	label("配置（キャンバス比 %）")
	pct := func(nm string, get func() *float64) {
		v := dfield(e, func() float64 { return round2(*get() * 100) }, func(x float64) { *get() = x / 100 })
		row(nm, func() { ui.NumberInput(v, -100, 200, 0.5).Label(nm).Style(s.Grow(1)) })
	}
	pct("横の位置", func() *float64 { return &n().Frame.X })
	pct("縦の位置", func() *float64 { return &n().Frame.Y })
	pct("幅", func() *float64 { return &n().Frame.Width })
	pct("高さ", func() *float64 { return &n().Frame.Height })
	anchors := []string{"左上", "上", "右上", "左", "中央", "右", "左下", "下", "右下"}
	anchorVals := []model.Anchor{model.AnchorTopLeft, model.AnchorTop, model.AnchorTopRight, model.AnchorLeft, model.AnchorCenter,
		model.AnchorRight, model.AnchorBottomLeft, model.AnchorBottom, model.AnchorBottomRight}
	anchor := dfield(e, func() string {
		if k := slices.Index(anchorVals, n().Frame.Anchor); k >= 0 {
			return anchors[k]
		}
		return "中央"
	}, func(v string) { n().Frame.Anchor = anchorVals[slices.Index(anchors, v)] })
	row("基準点", func() { ui.Select(anchor, anchors).Label("基準点").Style(s.Grow(1)) })

	if t := e.draft.Nodes[i].Kind.Text; t != nil {
		spec := func() *model.TextNodeSpec {
			if x := n().Kind.Text; x != nil {
				return x
			}
			return &model.TextNodeSpec{}
		}
		label("テキスト")
		e.refEditor("文字", func() *model.ValueRef { return &spec().Text }, model.PropString)
		e.refEditor("色", func() *model.ValueRef { return &spec().Color }, model.PropColor)
		size := dfield(e, func() float64 { return round2(spec().Font.RelativeSize * 100) }, func(v float64) { spec().Font.RelativeSize = max(0.001, v/100) })
		row("大きさ（高さ%）", func() { ui.NumberInput(size, 0.1, 50, 0.1).Label("文字の大きさ").Style(s.Grow(1)) })
		weights := []string{"細", "標準", "中", "太", "極太"}
		wv := []float64{-0.4, 0, 0.23, 0.4, 0.62}
		weight := dfield(e, func() string {
			best := 1
			for k, v := range wv {
				if abs(v-spec().Font.Weight) < abs(wv[best]-spec().Font.Weight) {
					best = k
				}
			}
			return weights[best]
		}, func(v string) { spec().Font.Weight = wv[slices.Index(weights, v)] })
		row("太さ", func() { ui.Select(weight, weights).Label("文字の太さ").Style(s.Grow(1)) })
		font := dfield(e, func() string { return spec().Font.Name }, func(v string) { spec().Font.Name = v })
		row("書体", func() { ui.TextInput(font).Label("書体の名前（空ならシステム）").Style(s.Grow(1)) })
		aligns := []string{"左", "中央", "右"}
		av := []model.TextAlign{model.AlignLeft, model.AlignCenter, model.AlignRight}
		align := dfield(e, func() string {
			if k := slices.Index(av, spec().Align); k >= 0 {
				return aligns[k]
			}
			return "中央"
		}, func(v string) { spec().Align = av[slices.Index(aligns, v)] })
		row("揃え", func() { ui.Select(align, aligns).Label("揃え").Style(s.Grow(1)) })
		ls := dfield(e, func() float64 { return round2(spec().LineSpacing * 100) }, func(v float64) { spec().LineSpacing = v / 100 })
		row("行間（%）", func() { ui.NumberInput(ls, -50, 200, 1).Label("行間").Style(s.Grow(1)) })
		sw := dfield(e, func() float64 { return round2(spec().StrokeWidth * 100) }, func(v float64) { spec().StrokeWidth = max(0, v/100) })
		row("縁取り（%）", func() { ui.NumberInput(sw, 0, 50, 0.5).Label("縁取りの太さ").Style(s.Grow(1)) })
		e.refEditor("縁取りの色", func() *model.ValueRef { return &spec().StrokeColor }, model.PropColor)
		sr := dfield(e, func() float64 { return round2(spec().ShadowRadius * 1000) }, func(v float64) { spec().ShadowRadius = max(0, v/1000) })
		row("影のぼかし（‰）", func() { ui.NumberInput(sr, 0, 100, 0.5).Label("影のぼかし").Style(s.Grow(1)) })
		sy := dfield(e, func() float64 { return round2(spec().ShadowOffset.Y * 1000) }, func(v float64) { spec().ShadowOffset.Y = v / 1000 })
		row("影の下ずれ（‰）", func() { ui.NumberInput(sy, -100, 100, 0.5).Label("影の下ずれ").Style(s.Grow(1)) })
		e.refEditor("影の色", func() *model.ValueRef { return &spec().ShadowColor }, model.PropColor)
	}
	if r := e.draft.Nodes[i].Kind.Rect; r != nil {
		spec := func() *model.RectNodeSpec {
			if x := n().Kind.Rect; x != nil {
				return x
			}
			return &model.RectNodeSpec{}
		}
		label("図形")
		e.refEditor("塗り", func() *model.ValueRef { return &spec().Fill }, model.PropColor)
		cr := dfield(e, func() float64 { return round2(spec().CornerRadius * 1000) }, func(v float64) { spec().CornerRadius = max(0, v/1000) })
		row("角の丸み（‰）", func() { ui.NumberInput(cr, 0, 500, 1).Label("角の丸み").Style(s.Grow(1)) })
		names := []string{"しない"}
		ids := []string{""}
		for _, other := range e.draft.Nodes {
			if other.Kind.Text != nil {
				names = append(names, other.Name)
				ids = append(ids, other.ID)
			}
		}
		fit := dfield(e, func() string {
			if f := spec().FitToNodeID; f != nil {
				if k := slices.Index(ids, *f); k >= 0 {
					return names[k]
				}
			}
			return "しない"
		}, func(v string) {
			id := ids[max(0, slices.Index(names, v))]
			if id == "" {
				spec().FitToNodeID = nil
			} else {
				spec().FitToNodeID = &id
			}
		})
		row("文字に合わせる", func() { ui.Select(fit, names).Label("文字に合わせる").Style(s.Grow(1)) })
		px := dfield(e, func() float64 { return round2(spec().Padding.X * 1000) }, func(v float64) { spec().Padding.X = v / 1000 })
		py := dfield(e, func() float64 { return round2(spec().Padding.Y * 1000) }, func(v float64) { spec().Padding.Y = v / 1000 })
		row("余白 横（‰）", func() { ui.NumberInput(px, 0, 500, 1).Label("余白 横").Style(s.Grow(1)) })
		row("余白 縦（‰）", func() { ui.NumberInput(py, 0, 500, 1).Label("余白 縦").Style(s.Grow(1)) })
	}
}

func abs(v float64) float64 {
	if v < 0 {
		return -v
	}
	return v
}

// refEditor は値の参照の欄。固定値か、同じ型の props のどれかに結ぶ。
func (e *templateEditor) refEditor(name string, ref func() *model.ValueRef, typ model.PropType) {
	opts := []string{"固定値"}
	for _, d := range e.draft.Props {
		if d.Type == typ {
			opts = append(opts, "props."+d.Key)
		}
	}
	bind := ui.NewSignal("固定値")
	if r := ref(); r.Literal == nil {
		bind.Set("props." + r.Prop)
	}
	ui.Watch(bind.Get, func(v, _ string) {
		r := ref()
		if key, ok := strings.CutPrefix(v, "props."); ok {
			if r.Prop != key {
				*r = model.Bind(key)
				e.reshaped()
			}
			return
		}
		if r.Literal == nil {
			def := model.PropValue{Type: typ}
			if d := e.draft.PropDef(r.Prop); d != nil {
				def = d.DefaultValue
			}
			*r = model.Literal(def)
			e.reshaped()
		}
	})
	row(name, func() { ui.Select(bind, opts).Label(name + "の値").Style(s.Grow(1)) })
	if ref().Literal == nil {
		return
	}
	lit := func() *model.PropValue {
		if l := ref().Literal; l != nil {
			return l
		}
		return &model.PropValue{}
	}
	switch typ {
	case model.PropString:
		v := dfield(e, func() string { return lit().String }, func(x string) { *lit() = model.StringValue(x) })
		ui.TextArea(v).Label(name).Style(s.Width(s.Fill), s.MinHeight(48))
	case model.PropColor:
		v := dfield(e, func() s.Color { return toStyle(lit().Color) }, func(x s.Color) { *lit() = model.ColorValue(fromStyle(x)) })
		row("", func() { ui.ColorWell(v).Label(name) })
	}
}

// MARK: - props

var propTypes = []string{"文字", "数", "色", "点", "真偽"}
var propTypeVals = []model.PropType{model.PropString, model.PropNumber, model.PropColor, model.PropPoint, model.PropBool}

func (e *templateEditor) propsEditor() {
	ui.Text("props（クリップごとに上書きできる項目）").Style(heading)
	for i := range e.draft.Props {
		id := e.draft.Props[i].ID
		d := func() *model.PropDef {
			if k := slices.IndexFunc(e.draft.Props, func(p model.PropDef) bool { return p.ID == id }); k >= 0 {
				return &e.draft.Props[k]
			}
			return &model.PropDef{}
		}
		ui.Column().Style(s.Width(s.Fill), s.Gap(4), s.Padding(8), s.Radius(6), s.Background(s.Palette.Surface)).Children(func() {
			lbl := dfield(e, func() string { return d().Label }, func(v string) { d().Label = v })
			key := dfield(e, func() string { return d().Key }, func(v string) {
				v = strings.TrimSpace(v)
				if v != "" && e.draft.PropDef(v) == nil {
					d().Key = v
				}
			})
			row("見出し", func() { ui.TextInput(lbl).Label("見出し").Style(s.Grow(1)) })
			row("key", func() { ui.TextInput(key).Label("key").Style(s.Grow(1)) })
			typ := dfield(e, func() string { return propTypes[max(0, slices.Index(propTypeVals, d().Type))] }, func(v string) {
				t := propTypeVals[slices.Index(propTypes, v)]
				if t != d().Type {
					d().Type = t
					d().DefaultValue = model.PropValue{Type: t}
					if t == model.PropColor {
						d().DefaultValue = model.ColorValue(model.MustHex("#FFFFFF"))
					}
					e.reshaped()
				}
			})
			row("型", func() { ui.Select(typ, propTypes).Label("型").Style(s.Grow(1)) })
			def := func() *model.PropValue { return &d().DefaultValue }
			switch d().Type {
			case model.PropString:
				v := dfield(e, func() string { return def().String }, func(x string) { *def() = model.StringValue(x) })
				ui.TextArea(v).Label("既定値").Style(s.Width(s.Fill), s.MinHeight(40))
			case model.PropNumber:
				v := dfield(e, func() float64 { return def().Number }, func(x float64) { *def() = model.NumberValue(x) })
				row("既定値", func() { ui.NumberInput(v, -10000, 10000, 0.01).Label("既定値").Style(s.Grow(1)) })
			case model.PropColor:
				v := dfield(e, func() s.Color { return toStyle(def().Color) }, func(x s.Color) { *def() = model.ColorValue(fromStyle(x)) })
				row("既定値", func() { ui.ColorWell(v).Label("既定値") })
			case model.PropBool:
				v := dfield(e, func() bool { return def().Bool }, func(x bool) { *def() = model.BoolValue(x) })
				ui.Switch(v, "既定値")
			}
			icons.Button(icons.Trash, "この項目を消す").OnClick(func() {
				e.draft.Props = slices.DeleteFunc(e.draft.Props, func(p model.PropDef) bool { return p.ID == id })
				e.reshaped()
			})
		})
	}
	icons.Button(icons.Plus, "項目を足す").Label("＋項目を足す").OnClick(func() {
		key := "prop"
		for k := 1; e.draft.PropDef(key) != nil; k++ {
			key = fmt.Sprintf("prop%d", k)
		}
		e.draft.Props = append(e.draft.Props, model.PropDef{ID: model.NewID(), Key: key, Label: "新しい項目", Type: model.PropString,
			DefaultValue: model.StringValue(""), ShowInBulkEditor: true})
		e.reshaped()
	})
	ui.Text("保存すると、key を変えた項目の上書き値はクリップ側も付け替わり、消した項目を指していたレイヤーはその既定値で固定される。").Style(muted)
}
