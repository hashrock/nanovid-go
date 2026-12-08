package studio

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/hashrock/nanovid-go/internal/icons"

	"github.com/hashrock/nanovid-go/model"
)

// inspector は右の列。選んだクリップの属性。何も選んでいなければプロジェクトの設定。
//
// 組み直すのは選択（とテキストのテンプレート）が変わったときだけ。値の変化では組み直さない
// （組み直すとスライダのドラッグが途切れる）。値は各欄が rev を見て追従する。
func (st *Studio) inspector() {
	shape := ui.NewSignal("")
	ui.Watch(func() string {
		st.rev.Get()
		var parts []string
		for _, c := range st.St.SelectedClips() {
			k := c.ID
			if c.Content.Text != nil {
				k += ":" + c.Content.Text.TemplateID
			}
			parts = append(parts, k)
		}
		return strings.Join(parts, ",")
	}, func(v, _ string) { shape.Set(v) })

	ui.ScrollView().Style(s.Width(290), s.Height(s.Fill), panel).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Padding(12), s.Gap(8)).Children(func() {
			ui.Dynamic(func() {
				shape.Get()
				st.St.EndCoalescing()
				clips := ui.Untrack(st.St.SelectedClips)
				if len(clips) == 0 {
					st.projectInspector()
					return
				}
				st.clipInspector(clips)
			})
		})
	})
}

// field は 1 つの値の欄の仲立ち。get が変わったら欄へ、欄が変わったら set へ。
func field[T comparable](st *Studio, get func() T, set func(v T)) *ui.Signal[T] {
	sig := ui.NewSignal(ui.Untrack(get))
	ui.Watch(func() T { st.rev.Get(); return get() }, func(v, _ T) { sig.Set(v) })
	ui.Watch(sig.Get, func(v, _ T) {
		if v != ui.Untrack(get) {
			set(v)
		}
	})
	return sig
}

func label(text string) { ui.Text(text).Style(heading, s.MarginTop(6)) }

func row(name string, body func()) {
	ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
		ui.Text(name).Style(s.FontSize(12), s.Width(78))
		ui.Row().Style(s.Grow(1), s.Gap(6), s.Align(s.Center)).Children(body)
	})
}

// MARK: - クリップ

func (st *Studio) clipInspector(clips []*model.Clip) {
	S := st.St
	first := clips[0]
	id := first.ID
	key := "insp:" + id
	cur := func() *model.Clip {
		if c := S.Clip(id); c != nil {
			return c
		}
		return &model.Clip{}
	}
	all := func(name string, fn func(c *model.Clip)) { S.UpdateSelected(key+name, fn) }

	if len(clips) == 1 {
		ui.Text(func() string { st.rev.Get(); return kindOf(&S.Project, cur()) }).Style(heading)
		name := field(st, func() string { return cur().Name }, func(v string) {
			S.UpdateClip(id, key+"name", func(c *model.Clip) { c.Name = v })
		})
		ui.TextInput(name).Label("名前").Style(s.Width(s.Fill))
	} else {
		ui.Textf("%d 本のクリップ（まとめて変える）", len(clips)).Style(heading)
	}
	ui.Text(func() string {
		st.rev.Get()
		c := cur()
		info := fmt.Sprintf("%s から %s（%s）", clock(c.Start), clock(c.End()), clock(c.Duration))
		if c.Content.Media != nil && c.Content.Media.SourceStart > 0 {
			info += fmt.Sprintf("\n素材の %s から", clock(c.Content.Media.SourceStart))
		}
		return info
	}).Style(muted, tabular)

	visual, audible := false, false
	for _, c := range clips {
		if !isAudio(&S.Project, c) {
			visual = true
		}
		if hasAudio(&S.Project, c) {
			audible = true
		}
	}

	if visual {
		label("見た目")
		op := field(st, func() float64 { return cur().Opacity }, func(v float64) {
			all("op", func(c *model.Clip) { c.Opacity = v })
		})
		row("不透明度", func() {
			ui.Slider(op, 0, 1).Label("不透明度").Style(s.Grow(1))
			ui.Text(func() string { return fmt.Sprintf("%.0f%%", op.Get()*100) }).Style(muted, tabular, s.Width(40))
		})
		st.transformFields(cur, all)
	}
	if audible {
		label("音")
		vol := field(st, func() float64 { return cur().Volume }, func(v float64) {
			all("vol", func(c *model.Clip) { c.Volume = v })
		})
		row("音量", func() {
			ui.Slider(vol, 0, 2).Label("音量").Style(s.Grow(1))
			ui.Text(func() string { return fmt.Sprintf("%.0f%%", vol.Get()*100) }).Style(muted, tabular, s.Width(40))
		})
	}

	label("フェード（秒）")
	fin := field(st, func() float64 { return cur().Fade.In }, func(v float64) {
		all("fin", func(c *model.Clip) { c.Fade.In = max(0, v); c.Fade = c.Fade.Clamped(c.Duration) })
	})
	fout := field(st, func() float64 { return cur().Fade.Out }, func(v float64) {
		all("fout", func(c *model.Clip) { c.Fade.Out = max(0, v); c.Fade = c.Fade.Clamped(c.Duration) })
	})
	row("イン", func() { ui.NumberInput(fin, 0, 600, 0.1).Label("フェードイン").Style(s.Grow(1)) })
	row("アウト", func() { ui.NumberInput(fout, 0, 600, 0.1).Label("フェードアウト").Style(s.Grow(1)) })

	// テキスト（同じテンプレートのものだけを選んでいるとき、props を編集できる）
	var tmpl *model.TextTemplate
	sameTemplate := true
	for _, c := range clips {
		if c.Content.Text == nil {
			sameTemplate = false
			break
		}
		t := S.Project.Template(c.Content.Text.TemplateID)
		if tmpl != nil && t != tmpl {
			sameTemplate = false
		}
		tmpl = t
	}
	if sameTemplate && tmpl != nil {
		st.textFields(cur, *tmpl)
	}

	ui.Row().Style(s.Gap(6), s.MarginTop(10)).Children(func() {
		icons.Button(icons.Copy, "複製").Tooltip("複製（D）").OnClick(S.DuplicateSelection)
		icons.Button(icons.Trash, "消す").Tooltip("消す（Delete）").OnClick(S.DeleteSelection)
	})
}

func (st *Studio) transformFields(cur func() *model.Clip, all func(string, func(c *model.Clip))) {
	px := field(st, func() float64 { return round2(cur().Transform.Position.X * 100) }, func(v float64) {
		all("px", func(c *model.Clip) { c.Transform.Position.X = v / 100 })
	})
	py := field(st, func() float64 { return round2(cur().Transform.Position.Y * 100) }, func(v float64) {
		all("py", func(c *model.Clip) { c.Transform.Position.Y = v / 100 })
	})
	sc := field(st, func() float64 { return round2(cur().Transform.Scale * 100) }, func(v float64) {
		all("sc", func(c *model.Clip) { c.Transform.Scale = max(0.01, v/100) })
	})
	rot := field(st, func() float64 { return round2(cur().Transform.Rotation * 180 / math.Pi) }, func(v float64) {
		all("rot", func(c *model.Clip) { c.Transform.Rotation = v * math.Pi / 180 })
	})
	row("横（%）", func() { ui.NumberInput(px, -200, 200, 1).Label("横の位置").Style(s.Grow(1)) })
	row("縦（%）", func() { ui.NumberInput(py, -200, 200, 1).Label("縦の位置").Style(s.Grow(1)) })
	row("大きさ（%）", func() { ui.NumberInput(sc, 1, 1000, 1).Label("大きさ").Style(s.Grow(1)) })
	row("回転（度）", func() { ui.NumberInput(rot, -360, 360, 1).Label("回転").Style(s.Grow(1)) })
	icons.Button(icons.Reset, "変形を戻す").OnClick(func() { all("", func(c *model.Clip) { c.Transform = model.Identity }) })
}

func (st *Studio) textFields(cur func() *model.Clip, tmpl model.TextTemplate) {
	S := st.St
	label("テロップ")
	names := []string{}
	ids := map[string]string{}
	for _, t := range S.Project.TextTemplates {
		names = append(names, t.Name)
		ids[t.Name] = t.ID
	}
	chosen := ui.NewSignal(tmpl.Name)
	ui.Watch(chosen.Get, func(v, _ string) {
		if id, ok := ids[v]; ok && id != tmpl.ID {
			S.Retemplate(id)
		}
	})
	row("テンプレート", func() { ui.Select(chosen, names).Label("テンプレート").Style(s.Grow(1)) })
	icons.Button(icons.Edit, "テンプレートを編集…").OnClick(func() { st.templates.Edit(tmpl.ID) })

	for _, d := range tmpl.Props {
		k := d.Key
		get := func() model.PropValue {
			c := cur()
			if c.Content.Text == nil {
				return d.DefaultValue
			}
			v, _ := c.Content.Text.Value(k, tmpl)
			return v
		}
		set := func(v model.PropValue) { S.SetTextProp(k, v, "prop:"+k) }
		overridden := func() bool {
			st.rev.Get()
			c := cur()
			if c.Content.Text == nil {
				return false
			}
			_, ok := c.Content.Text.Props[k]
			return ok
		}
		name := d.Label
		if name == "" {
			name = d.Key
		}
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.MarginTop(4)).Children(func() {
			ui.Text(name).Style(s.FontSize(12), s.Grow(1))
			ui.Show(overridden, func() {
				icons.IconButton(icons.Reset, "既定に戻す").Style(smallButton).OnClick(func() { S.ResetTextProp(k) })
			})
		})
		switch d.Type {
		case model.PropString:
			v := field(st, func() string { return get().String }, func(x string) { set(model.StringValue(x)) })
			ui.TextArea(v).Label(name).Style(s.Width(s.Fill), s.MinHeight(56))
		case model.PropNumber:
			v := field(st, func() float64 { return get().Number }, func(x float64) { set(model.NumberValue(x)) })
			ui.NumberInput(v, -10000, 10000, 0.01).Label(name).Style(s.Width(s.Fill))
		case model.PropBool:
			v := field(st, func() bool { return get().Bool }, func(x bool) { set(model.BoolValue(x)) })
			ui.Switch(v, name)
		case model.PropColor:
			v := field(st, func() s.Color { return toStyle(get().Color) }, func(x s.Color) { set(model.ColorValue(fromStyle(x))) })
			ui.ColorWell(v).Label(name)
		case model.PropPoint:
			x := field(st, func() float64 { return get().Point.X }, func(n float64) {
				p := get().Point
				p.X = n
				set(model.PointValue(p))
			})
			y := field(st, func() float64 { return get().Point.Y }, func(n float64) {
				p := get().Point
				p.Y = n
				set(model.PointValue(p))
			})
			row("横", func() { ui.NumberInput(x, -10, 10, 0.01).Label(name + " X").Style(s.Grow(1)) })
			row("縦", func() { ui.NumberInput(y, -10, 10, 0.01).Label(name + " Y").Style(s.Grow(1)) })
		}
	}
}

func toStyle(c model.Color) s.Color {
	b := func(v float64) uint8 { return uint8(math.Round(max(0, min(1, v)) * 255)) }
	return s.RGBA(b(c.R), b(c.G), b(c.B), float32(c.A))
}

func fromStyle(c s.Color) model.Color {
	return model.Color{R: float64(c.R) / 255, G: float64(c.G) / 255, B: float64(c.B) / 255, A: float64(c.A) / 255}
}

func round2(v float64) float64 { return math.Round(v*100) / 100 }

func isAudio(p *model.Project, c *model.Clip) bool {
	if c.Content.Media == nil {
		return false
	}
	a := p.Asset(c.Content.Media.AssetID)
	return a != nil && a.Kind == model.AssetAudio
}

func hasAudio(p *model.Project, c *model.Clip) bool {
	if c.Content.Media == nil {
		return false
	}
	a := p.Asset(c.Content.Media.AssetID)
	return a != nil && (a.Kind == model.AssetAudio || a.HasAudio)
}

func kindOf(p *model.Project, c *model.Clip) string {
	switch {
	case c.Content.Text != nil:
		return "テロップ"
	case c.Content.Media != nil:
		if a := p.Asset(c.Content.Media.AssetID); a != nil {
			return map[model.AssetKind]string{model.AssetVideo: "映像", model.AssetAudio: "音", model.AssetImage: "画像"}[a.Kind] + "・" + a.DisplayName
		}
	}
	return "クリップ"
}

// MARK: - プロジェクト

var canvasPresets = []string{"1920×1080（横）", "1080×1920（縦）", "1280×720（横）", "1080×1080（正方形）", "3840×2160（4K）"}

func (st *Studio) projectInspector() {
	S := st.St
	ui.Text("プロジェクト").Style(heading)
	name := field(st, func() string { return S.Project.Name }, func(v string) {
		S.EditCoalescing("proj-name", func(p *model.Project) { p.Name = v })
	})
	row("名前", func() { ui.TextInput(name).Label("プロジェクトの名前").Style(s.Grow(1)) })

	label("キャンバス")
	size := field(st, func() string {
		c := S.Project.Canvas
		want := fmt.Sprintf("%d×%d", c.Width, c.Height)
		if i := slices.IndexFunc(canvasPresets, func(p string) bool { return strings.HasPrefix(p, want+"（") }); i >= 0 {
			return canvasPresets[i]
		}
		return want
	}, func(v string) {
		w, h, ok := parseSize(v)
		if ok {
			S.SetCanvas(w, h, S.Project.Canvas.FPS)
		}
	})
	row("大きさ", func() { ui.Select(size, canvasPresets).Label("キャンバスの大きさ").Style(s.Grow(1)) })
	fps := field(st, func() string { return strconv.Itoa(S.Project.Canvas.FPS) }, func(v string) {
		if n, err := strconv.Atoi(v); err == nil {
			S.SetCanvas(S.Project.Canvas.Width, S.Project.Canvas.Height, n)
		}
	})
	row("コマの速さ", func() { ui.Select(fps, []string{"24", "25", "30", "50", "60"}).Label("fps").Style(s.Grow(1)) })

	label("書き出す範囲（秒）")
	start := field(st, func() float64 { return round2(S.Project.OutputStart()) }, func(v float64) { S.SetOutputStart(v, "out-start") })
	end := field(st, func() float64 { return round2(S.Project.OutputEnd()) }, func(v float64) { S.SetOutputEnd(v, "out-end") })
	row("開始", func() {
		ui.NumberInput(start, 0, 100000, 0.1).Label("開始").Style(s.Grow(1))
		icons.IconButton(icons.Here, "開始を再生ヘッドの位置にする").OnClick(func() { S.SetOutputStart(S.Playhead, "") })
	})
	row("終了", func() {
		ui.NumberInput(end, 0, 100000, 0.1).Label("終了").Style(s.Grow(1))
		icons.IconButton(icons.Here, "終了を再生ヘッドの位置にする").OnClick(func() { S.SetOutputEnd(S.Playhead, "") })
	})
	ui.Text(func() string {
		st.rev.Get()
		if S.Project.OutputRange == nil {
			return "クリップに合わせて決まる"
		}
		return "決めた範囲で書き出す"
	}).Style(muted)
	icons.Button(icons.FitRange, "クリップに合わせる").OnClick(S.ResetOutputRange)

	label("使い方")
	ui.Text("クリックで選ぶ・Shift で足す・何もない所をドラッグで囲む。端をドラッグで長さ、真ん中で移動（上下でトラックを移る）。\n" +
		"S 分割、D 複製、Delete 削除、⌥⌘Delete 詰めて削除、Q / W 範囲を抜いて詰める、Space 再生、← → コマ送り、J / L 1 秒、⌘Z 取り消し。\n" +
		"タイムラインは横スクロールで移動、⌘ を押しながらで拡大。").Style(muted)
}

func parseSize(v string) (w, h int, ok bool) {
	v, _, _ = strings.Cut(v, "（")
	a, b, found := strings.Cut(v, "×")
	if !found {
		return 0, 0, false
	}
	w, e1 := strconv.Atoi(a)
	h, e2 := strconv.Atoi(b)
	return w, h, e1 == nil && e2 == nil && w > 0 && h > 0
}
