package studio

import (
	"fmt"
	"math"
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/hashrock/nanovid-go/internal/icons"

	"github.com/hashrock/nanovid-go/model"
)

const (
	rulerH   = 18
	rowH     = 30 // クリップ（24）と上下の間（3 ずつ）
	headerW  = 148
	edgeGrab = 6 // クリップの端をつかめる幅（DIP）
	minZoom  = 4
	maxZoom  = 1200
)

// lanes は表示の順のトラック。映像は前面（後ろのトラック）が上、音声はその下（Swift 版と同じ）。
func lanes(p *model.Project) []*model.Track {
	var out []*model.Track
	for i := len(p.Tracks) - 1; i >= 0; i-- {
		if p.Tracks[i].Kind == model.TrackVideo {
			out = append(out, &p.Tracks[i])
		}
	}
	for i := range p.Tracks {
		if p.Tracks[i].Kind == model.TrackAudio {
			out = append(out, &p.Tracks[i])
		}
	}
	return out
}

func laneIDs(p *model.Project) []string {
	var ids []string
	for _, t := range lanes(p) {
		ids = append(ids, t.ID)
	}
	return ids
}

// drag はタイムラインの上でのドラッグ。
type drag struct {
	kind     dragKind
	clipID   string
	x0, y0   float32
	t0       float64 // 押したところの時刻
	start0   float64 // 押したクリップの元の始まり
	lane0    int
	key      string
	base     map[string]bool // 矩形選択の前の選択（Shift で足すとき）
	additive bool
	moved    bool
	x1, y1   float32
}

type dragKind int

const (
	dragNone dragKind = iota
	dragScrub
	dragMove
	dragTrimLeft
	dragTrimRight
	dragBand
)

var dragSerial int

// timelineView はトラックの見出しとクリップの並び。
func (st *Studio) timelineView() {
	ui.Column().Style(s.Width(s.Fill), s.Height(260)).Children(func() {
		st.timelineBar()
		ui.Show(func() bool { return st.bottomTab.Get() == 0 }, func() {
			ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill)).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Start)).Children(func() {
					st.trackHeaders()
					st.lanesCanvas()
				})
			})
			ui.Row().Style(s.Width(s.Fill), panel).Children(func() {
				ui.Box().Style(s.Width(headerW))
				st.hScrollbar()
			})
		}, st.captionsView)
	})
}

func (st *Studio) trackHeaders() {
	ui.Column().Style(s.Width(headerW), panel).Children(func() {
		ui.Box().Style(s.Height(rulerH))
		ui.Dynamic(func() {
			p := st.project()
			for _, t := range lanes(p) {
				id, kind := t.ID, t.Kind
				ui.Row().Group().Style(s.Height(rowH), s.Padding(0, 4, 0, 8), s.Gap(5), s.Align(s.Center)).Children(func() {
					ui.Icon(trackIcon(p, t)).Style(s.Width(12), s.Height(12), s.TextColor(s.Palette.TextMuted))
					ui.Text(t.Name).Style(s.Grow(1), s.FontSize(11), s.MaxLines(1)).Tooltip(t.Name)
					if kind == model.TrackVideo {
						st.trackToggle(id, "隠す", t.IsHidden, icons.Hidden, icons.Shown, func(t *model.Track) { t.IsHidden = !t.IsHidden })
					}
					st.trackToggle(id, "消音", t.IsMuted, icons.Muted, icons.Sound, func(t *model.Track) { t.IsMuted = !t.IsMuted })
					st.trackToggle(id, "固定", t.IsLocked, icons.Locked, icons.Unlocked, func(t *model.Track) { t.IsLocked = !t.IsLocked })
				}).Label(t.Name).ContextMenu(func(m *ui.Menu) { st.trackMenu(m, id) })
			}
		})
	})
}

// trackMenu はトラックの見出しの右クリック。
func (st *Studio) trackMenu(m *ui.Menu, id string) {
	i := st.St.TrackIndex(id)
	if i < 0 {
		return
	}
	t := st.St.Project.Tracks[i]
	flip := func(f func(t *model.Track)) func() { return func() { st.St.UpdateTrack(id, f) } }
	if t.Kind == model.TrackVideo {
		m.Item(map[bool]string{true: "トラックを表示", false: "トラックを隠す"}[t.IsHidden]).OnClick(flip(func(t *model.Track) { t.IsHidden = !t.IsHidden }))
	}
	m.Item(map[bool]string{true: "消音をやめる", false: "消音"}[t.IsMuted]).OnClick(flip(func(t *model.Track) { t.IsMuted = !t.IsMuted }))
	m.Item(map[bool]string{true: "固定をやめる", false: "固定"}[t.IsLocked]).OnClick(flip(func(t *model.Track) { t.IsLocked = !t.IsLocked }))
	m.Separator()
	m.Item("上へ").OnClick(func() { st.moveLane(id, -1) })
	m.Item("下へ").OnClick(func() { st.moveLane(id, 1) })
	m.Separator()
	m.Item("トラックを消す").Danger().OnClick(func() { st.St.RemoveTrack(id) })
}

// clipIcon はクリップの種類のアイコン（種類は色でなくアイコンで見分ける。Swift 版と同じ）。
func clipIcon(p *model.Project, t *model.Track, c *model.Clip) *ui.SVG {
	switch {
	case c.Content.Text != nil:
		return icons.Text
	case t.Kind == model.TrackAudio:
		return icons.Waveform
	case c.Content.Media != nil:
		if a := p.Asset(c.Content.Media.AssetID); a != nil && a.Kind == model.AssetImage {
			return icons.Image
		}
	}
	return icons.Video
}

// trackIcon はトラックの見出しのアイコン。載っているクリップが全部同じ種類ならそのアイコン、
// 混ざっているか空なら映像（音声のトラックは波形）。
func trackIcon(p *model.Project, t *model.Track) *ui.SVG {
	if t.Kind == model.TrackAudio {
		return icons.Waveform
	}
	var one *ui.SVG
	for i := range t.Clips {
		ic := clipIcon(p, t, &t.Clips[i])
		if one != nil && ic != one {
			return icons.Video
		}
		one = ic
	}
	if one == nil {
		return icons.Video
	}
	return one
}

// moveLane は表示の上下でトラックを動かす。映像は表示が逆順なので向きを反す。
func (st *Studio) moveLane(id string, dir int) {
	i := st.St.TrackIndex(id)
	if i < 0 {
		return
	}
	if st.St.Project.Tracks[i].Kind == model.TrackVideo {
		dir = -dir
	}
	// 同じ種類の隣と入れ替える。
	k := st.St.Project.Tracks[i].Kind
	for j := i + dir; j >= 0 && j < len(st.St.Project.Tracks); j += dir {
		if st.St.Project.Tracks[j].Kind == k {
			st.St.MoveTrack(id, j-i)
			return
		}
	}
}

// trackToggle はトラックの切り替え（隠す・消音・固定）。オンのときはいつも、オフのときは
// 見出しにポインタが乗ったときだけ出す（ふだんは見出しを名前だけにする）。
func (st *Studio) trackToggle(id, label string, on bool, onIcon, offIcon *ui.SVG, flip func(t *model.Track)) {
	icon := offIcon
	look := s.Of(s.Opacity(0), s.GroupHover(s.Opacity(1)), s.TextColor(s.Palette.TextMuted))
	if on {
		icon = onIcon
		look = s.TextColor(s.Hex("#ea7a10"))
	}
	ui.Button("").Label(label).Tooltip(label).OnClick(func() { st.St.UpdateTrack(id, flip) }).Children(func() {
		ui.Icon(icon).Style(s.Width(12), s.Height(12))
	}).Style(s.Padding(2), look)
}

// MARK: - 横スクロール

// scrollSpan は横スクロールの物差し：見えている長さと、スクロールできる全体の長さ（秒）。
// 全体は中身の終わりより見えている長さの半分だけ先まで（後ろに足す余地）。
func (st *Studio) scrollSpan() (view, total float64) {
	w := st.lanesWidth
	if w <= 0 {
		w = 800
	}
	view = float64(w) / st.zoom.Peek()
	p := &st.St.Project
	total = max(p.ContentEnd(), p.OutputEnd(), st.St.Playhead) + view/2
	return view, max(total, st.scrollX.Peek()+view)
}

// hScrollbar はタイムラインの下の横スクロールバー。つまみをドラッグするか、溝を押して動かす。
func (st *Studio) hScrollbar() {
	const h = 12
	var (
		grab   float32 = -1 // つまんだ所（つまみの左端から）。-1 ならつまんでいない
		frozen float64      // ドラッグ中の全体の長さ（動かすと全体も変わるので固める）
	)
	thumb := func(r ui.Rect, total float64) (x, w float32) {
		view, _ := st.scrollSpan()
		w = max(24, min(r.W, r.W*float32(view/total)))
		if total > view {
			x = (r.W - w) * float32(st.scrollX.Peek()/(total-view))
		}
		return min(max(0, x), r.W-w), w
	}
	el := ui.Box().Style(s.Grow(1), s.Height(h)).Label("タイムラインの横スクロール")
	el.Draw(func(p *ui.Painter, r ui.Rect) {
		_, total := st.scrollSpan()
		if grab >= 0 {
			total = frozen
		}
		x, w := thumb(ui.Rect{W: r.W}, total)
		p.Fill(ui.Rect{X: r.X, Y: r.Y + 3, W: r.W, H: h - 6}, s.Palette.TextMuted.Alpha(0.10), (h-6)/2)
		c := s.Palette.TextMuted.Alpha(0.35)
		if grab >= 0 {
			c = s.Palette.TextMuted.Alpha(0.6)
		}
		p.Fill(ui.Rect{X: r.X + x, Y: r.Y + 3, W: w, H: h - 6}, c, (h-6)/2)
	})
	ui.Effect(func() {
		st.rev.Get()
		st.zoom.Get()
		st.scrollX.Get()
		st.playhead.Get()
		el.Repaint()
	})
	moveTo := func(ev ui.PointerEvent) {
		b := el.Bounds()
		view, _ := st.scrollSpan()
		_, w := thumb(ui.Rect{W: b.W}, frozen)
		if b.W <= w || frozen <= view {
			return
		}
		f := float64((ev.X - grab) / (b.W - w))
		st.scrollX.Set(max(0, min(1, f)) * (frozen - view))
	}
	el.OnPointer(func(ev ui.PointerEvent) {
		switch ev.Kind {
		case ui.PointerPress:
			if ev.Button != 0 {
				return
			}
			_, frozen = st.scrollSpan()
			x, w := thumb(ui.Rect{W: el.Bounds().W}, frozen)
			if ev.X >= x && ev.X <= x+w {
				grab = ev.X - x
			} else {
				grab = w / 2 // 溝を押したら、つまみの真ん中をそこへ
				moveTo(ev)
			}
			el.Repaint()
		case ui.PointerMove:
			if grab >= 0 {
				moveTo(ev)
			}
		case ui.PointerRelease:
			grab = -1
			el.Repaint()
		}
	})
	el.OnScroll(func(ev ui.ScrollEvent) bool {
		dx, dy := ev.Distance()
		if dx == 0 {
			dx = dy
		}
		st.scrollX.Set(max(0, st.scrollX.Peek()-float64(dx)/st.zoom.Peek()))
		return true
	})
}

// MARK: - 時刻と位置

func (st *Studio) xOf(t float64) float32 {
	return float32((t - st.scrollX.Peek()) * st.zoom.Peek())
}

func (st *Studio) tOf(x float32) float64 {
	return st.scrollX.Peek() + float64(x)/st.zoom.Peek()
}

// zoomBy は拡大率を変える。at（DIP、-1 なら再生ヘッド）の時刻が動かないように。
func (st *Studio) zoomBy(f float64, at float32) {
	anchor := st.St.Playhead
	if at >= 0 {
		anchor = st.tOf(at)
	}
	ax := (anchor - st.scrollX.Peek()) * st.zoom.Peek()
	z := max(minZoom, min(maxZoom, st.zoom.Peek()*f))
	st.zoom.Set(z)
	st.scrollX.Set(max(0, anchor-ax/z))
}

// zoomTo は拡大率を z にする（再生ヘッドの位置を動かさずに）。
func (st *Studio) zoomTo(z float64) { st.zoomBy(z/st.zoom.Peek(), -1) }

func (st *Studio) zoomToFit() {
	end := max(st.St.Project.ContentEnd(), st.St.Project.OutputEnd(), 5)
	w := st.lanesWidth
	if w <= 0 {
		w = 800
	}
	st.zoom.Set(max(minZoom, min(maxZoom, float64(w-20)/end)))
	st.scrollX.Set(0)
}

// hit はタイムラインの点にあるもの。
type hit struct {
	lane  int    // -1 ならルーラー、lanes の数以上なら空き
	clip  string // クリップの ID（無ければ空）
	start float64
	edge  dragKind // 端をつかんだら dragTrimLeft / dragTrimRight
}

func (st *Studio) hitTest(x, y float32) hit {
	if y < rulerH {
		return hit{lane: -1}
	}
	ls := lanes(&st.St.Project)
	li := int((y - rulerH) / rowH)
	h := hit{lane: li}
	if li >= len(ls) {
		return h
	}
	clips := ls[li].Clips
	// 中に入っているものを先に探し、無ければ端のすぐ外（2 DIP）まで見る。
	// 重なっていれば後ろ（上に描いたもの）を取る。
	for _, slack := range []float32{0, 2} {
		for i := len(clips) - 1; i >= 0; i-- {
			c := clips[i]
			x0, x1 := st.xOf(c.Start), st.xOf(c.End())
			if x < x0-slack || x > x1+slack {
				continue
			}
			h.clip, h.start = c.ID, c.Start
			grab := min(float32(edgeGrab), (x1-x0)/3)
			switch {
			case x-x0 <= grab:
				h.edge = dragTrimLeft
			case x1-x <= grab:
				h.edge = dragTrimRight
			}
			return h
		}
	}
	return h
}

// MARK: - 描く

func (st *Studio) lanesCanvas() {
	var d drag
	el := ui.Box().Style(s.Grow(1), s.Height(func() float32 {
		return rulerH + float32(len(lanes(st.project())))*rowH + rowH
	})).Focusable().FocusRing(false).Label("タイムラインのクリップ")
	el.Draw(func(p *ui.Painter, r ui.Rect) {
		st.lanesWidth = r.W
		p.Clip(r, 0, func() { st.paintTimeline(p, r, &d) })
	})
	ui.Effect(func() {
		st.rev.Get()
		st.playhead.Get()
		if pr := st.prev.Get(); pr != nil {
			pr.Player.IsPlaying() // 再生を始めたら、毎フレーム描き始める
		}
		st.zoom.Get()
		st.scrollX.Get()
		el.Repaint()
	})
	el.OnScroll(func(ev ui.ScrollEvent) bool {
		dx, dy := ev.Distance()
		if ev.Mods&(ui.Cmd|ui.Ctrl) != 0 {
			st.zoomBy(math.Exp(-float64(dy)*0.01), ev.X)
			return true
		}
		if dx == 0 && ev.Mods&ui.Shift == 0 {
			return false // 縦はスクロールに任せる
		}
		if dx == 0 {
			dx = dy
		}
		st.scrollX.Set(max(0, st.scrollX.Peek()-float64(dx)/st.zoom.Peek()))
		return true
	})
	el.OnPointer(func(ev ui.PointerEvent) {
		switch ev.Kind {
		case ui.PointerPress:
			if ev.Button != 0 {
				return
			}
			d = st.press(ev)
			el.Repaint()
		case ui.PointerMove:
			if d.kind == dragNone {
				return
			}
			d.x1, d.y1 = ev.X, ev.Y
			if !d.moved && math.Hypot(float64(ev.X-d.x0), float64(ev.Y-d.y0)) < 3 && d.kind != dragScrub {
				return
			}
			d.moved = true
			st.dragTo(&d, ev)
			el.Repaint()
		case ui.PointerRelease:
			if d.kind == dragMove && !d.moved && ev.Mods&ui.Shift == 0 {
				// 動かさずに離したら、そのクリップだけを選ぶ。
				st.St.Select(d.clipID, false)
			}
			st.St.EndCoalescing()
			d = drag{}
			el.Repaint()
		}
	})
	el.OnDrop(func(a assetDrag, at ui.Point) {
		b := el.Bounds()
		st.dropAsset(a, at.X-b.X, at.Y-b.Y)
	})
	el.OnDrop(func(t templateDrag, at ui.Point) {
		b := el.Bounds()
		st.dropTemplate(t, at.X-b.X, at.Y-b.Y)
	})
	el.OnFileDrop(func(files []string) { st.importFiles(files, true) })
}

func (st *Studio) press(ev ui.PointerEvent) drag {
	h := st.hitTest(ev.X, ev.Y)
	d := drag{x0: ev.X, y0: ev.Y, x1: ev.X, y1: ev.Y, t0: st.tOf(ev.X)}
	dragSerial++
	d.key = fmt.Sprintf("drag-%d", dragSerial)
	switch {
	case h.lane < 0:
		d.kind = dragScrub
		st.SetPlayhead(d.t0)
	case h.clip != "":
		d.clipID, d.start0, d.lane0 = h.clip, h.start, h.lane
		shift := ev.Mods&ui.Shift != 0
		switch {
		case h.edge != dragNone && !shift:
			d.kind = h.edge
			st.St.Select(h.clip, false)
		case shift:
			st.St.Select(h.clip, true)
			d.kind = dragNone
		default:
			if !st.St.Selected[h.clip] {
				st.St.Select(h.clip, false)
			}
			d.kind = dragMove
		}
	default:
		d.kind = dragBand
		d.additive = ev.Mods&ui.Shift != 0
		d.base = map[string]bool{}
		if d.additive {
			for id := range st.St.Selected {
				d.base[id] = true
			}
		} else {
			st.St.ClearSelection()
		}
	}
	return d
}

func (st *Studio) dragTo(d *drag, ev ui.PointerEvent) {
	t := st.tOf(ev.X)
	switch d.kind {
	case dragScrub:
		st.SetPlayhead(t)
	case dragMove:
		c := st.St.Clip(d.clipID)
		if c == nil {
			return
		}
		order := laneIDs(&st.St.Project)
		ti, _ := st.St.Locate(d.clipID)
		cur := slices.Index(order, st.St.Project.Tracks[ti].ID)
		want := d.lane0 + int(math.Floor(float64(ev.Y-d.y0)/rowH+0.5))
		want = max(0, min(len(order)-1, want))
		target := d.start0 + (t - d.t0)
		st.St.MoveClips(st.St.Selected, target-c.Start, want-cur, order, d.key)
	case dragTrimLeft:
		st.St.TrimLeft(d.clipID, t, d.key)
	case dragTrimRight:
		st.St.TrimRight(d.clipID, t, d.key)
	case dragBand:
		ls := lanes(&st.St.Project)
		y0, y1 := min(d.y0, ev.Y), max(d.y0, ev.Y)
		ids := map[string]bool{}
		for i, l := range ls {
			top := float32(rulerH + i*rowH)
			if y1 >= top && y0 <= top+rowH {
				ids[l.ID] = true
			}
		}
		a, b := st.tOf(min(d.x0, ev.X)), st.tOf(max(d.x0, ev.X))
		st.St.SelectRange(a, b, ids, d.additive, d.base)
	}
}

func (st *Studio) paintTimeline(p *ui.Painter, r ui.Rect, d *drag) {
	proj := &st.St.Project
	zoom := st.zoom.Peek()
	text := func(str string, x, y float32, size float32, c s.Color, maxW float32) {
		l := p.ShapeText(str, s.Of(s.FontSize(size)), 0)
		if maxW > 0 {
			p.Clip(ui.Rect{X: x, Y: y - 2, W: maxW, H: size * 2}, 0, func() { p.Text(l, x, y, c) })
			return
		}
		p.Text(l, x, y, c)
	}
	ox, oy := r.X, r.Y
	x := func(t float64) float32 { return ox + st.xOf(t) }

	// 地。トラックは灰色、クリップは白で、枠を付けずに明暗だけで分ける（Swift 版と同じ）。
	p.Fill(r, s.Palette.Background, 0)
	lanesTop := oy + rulerH
	nLanes := len(lanes(proj))
	p.Fill(ui.Rect{X: ox, Y: lanesTop, W: r.W, H: float32(nLanes * rowH)}, laneColor, 0)

	// ルーラー
	p.Fill(ui.Rect{X: ox, Y: oy, W: r.W, H: rulerH}, s.Palette.Surface, 0)
	step := 1.0
	for _, c := range []float64{1.0 / float64(proj.Canvas.FPS), 0.1, 0.25, 0.5, 1, 2, 5, 10, 15, 30, 60, 120, 300, 600} {
		step = c
		if c*zoom >= 70 {
			break
		}
	}
	first := math.Floor(st.scrollX.Peek()/step) * step
	for t := first; x(t) < ox+r.W; t += step {
		if t < 0 {
			continue
		}
		xx := x(t)
		p.Line(xx, oy+rulerH-5, xx, oy+rulerH, 1, s.Palette.TextMuted.Alpha(0.6))
		text(rulerLabel(t, step), xx+3, oy+3, 9, s.Palette.TextMuted, 0)
	}
	p.Line(ox, oy+rulerH-0.5, ox+r.W, oy+rulerH-0.5, 1, s.Palette.Border)

	// トラック
	for i, l := range lanes(proj) {
		top := lanesTop + float32(i*rowH)
		if l.IsLocked {
			for xx := ox - float32(math.Mod(float64(st.xOf(0)), 8)); xx < ox+r.W; xx += 8 {
				p.Line(xx, top+rowH, xx+rowH, top, 1, s.RGBA(255, 255, 255, 0.12))
			}
		}
		for ci := range l.Clips {
			c := &l.Clips[ci]
			x0, x1 := x(c.Start), x(c.End())
			if x1 < ox || x0 > ox+r.W {
				continue
			}
			box := ui.Rect{X: x0, Y: top + 3, W: max(2, x1-x0-1), H: rowH - 6}
			fill, ink := clipFill, clipInk
			if l.IsHidden || l.IsMuted {
				fill, ink = clipFill.Alpha(0.55), clipInk.Alpha(0.5)
			}
			p.Fill(box, fill, 4)
			// フェード：端から内へ薄くなる影
			if c.Fade.In > 0 {
				fw := min(box.W, float32(c.Fade.In*zoom))
				p.FillGradient(ui.Rect{X: box.X, Y: box.Y, W: fw, H: box.H}, ui.LinearGradient{From: s.RGBA(0, 0, 0, 0.3), To: s.RGBA(0, 0, 0, 0), Angle: 90}, 4)
			}
			if c.Fade.Out > 0 {
				fw := min(box.W, float32(c.Fade.Out*zoom))
				p.FillGradient(ui.Rect{X: box.X + box.W - fw, Y: box.Y, W: fw, H: box.H}, ui.LinearGradient{From: s.RGBA(0, 0, 0, 0), To: s.RGBA(0, 0, 0, 0.3), Angle: 90}, 4)
			}
			label := c.Name
			if c.Content.Text != nil {
				if t := proj.Template(c.Content.Text.TemplateID); t != nil {
					if v := firstString(c.Content.Text, t); v != "" {
						label = v
					}
				}
			}
			p.Clip(box, 4, func() {
				lx := box.X + 7
				if box.W > 26 {
					p.Icon(clipIcon(proj, l, c), ui.Rect{X: lx, Y: box.Y + (box.H-12)/2, W: 12, H: 12}, ink)
					lx += 17
				}
				if w := box.X + box.W - lx - 5; w > 12 {
					drawLabel(p, label, lx, box.Y+(box.H-15)/2, w, ink)
				}
			})
			if st.St.Selected[c.ID] {
				p.Border(box, s.Palette.Accent, 2.5, 4)
			}
		}
	}

	// 書き出す範囲の外は地をかぶせて薄く、範囲の両端はルーラーに旗を立てる。
	outA, outB := x(proj.OutputStart()), x(proj.OutputEnd())
	wash := s.Palette.Background.Alpha(0.55)
	if outA > ox {
		p.Fill(ui.Rect{X: ox, Y: lanesTop, W: outA - ox, H: r.H - rulerH}, wash, 0)
	}
	if outB < ox+r.W {
		p.Fill(ui.Rect{X: outB, Y: lanesTop, W: ox + r.W - outB, H: r.H - rulerH}, wash, 0)
	}
	flag := func(xx float32, right bool) {
		var f ui.Path
		d := float32(7)
		if !right {
			d = -7
		}
		f.MoveTo(xx, oy)
		f.LineTo(xx+d, oy)
		f.LineTo(xx, oy+9)
		f.Close()
		p.FillPath(&f, s.Palette.Accent)
		p.Line(xx, oy, xx, oy+rulerH, 1.5, s.Palette.Accent)
	}
	flag(outA, true)
	flag(outB, false)

	// 切り抜きの印
	if r0, ok := st.St.PendingExtract(); ok {
		a, b := x(r0.Start), x(r0.End)
		p.Fill(ui.Rect{X: a, Y: oy, W: max(1, b-a), H: r.H}, s.RGBA(249, 115, 22, 0.16), 0)
		p.Line(a, oy, a, oy+r.H, 2, s.RGBA(249, 115, 22, 1))
	}
	// 矩形選択
	if d.kind == dragBand && d.moved {
		band := ui.Rect{X: ox + min(d.x0, d.x1), Y: oy + min(d.y0, d.y1), W: abs32(d.x1 - d.x0), H: abs32(d.y1 - d.y0)}
		p.Fill(band, s.Palette.Accent.Alpha(0.15), 0)
		p.Border(band, s.Palette.Accent, 1, 0)
	}
	// 再生ヘッド
	ph := x(st.playhead.Peek())
	if pr := st.prev.Peek(); pr != nil {
		// 再生中は playhead（コマ単位、0.25 秒ごとにしか知らされない）ではなく
		// プレイヤーの時計から毎フレーム描く。
		if t, ok := pr.LiveTime(); ok {
			ph = x(t)
			p.AnimationFrame()
		}
	}
	p.Line(ph, oy, ph, oy+r.H, 1.5, s.Hex("#e5484d"))
	var tri ui.Path
	tri.MoveTo(ph-5, oy)
	tri.LineTo(ph+5, oy)
	tri.LineTo(ph, oy+7)
	tri.Close()
	p.FillPath(&tri, s.Hex("#e5484d"))
}

// タイムラインの色（Swift 版の TimelinePalette のライト）。
var (
	laneColor = s.Hex("#9e9e9e")
	clipFill  = s.Hex("#ffffff")
	clipInk   = s.Hex("#000000")
	clipLabel = s.Of(s.FontSize(12), s.FontWeight(s.Medium))
)

// drawLabel は str を 1 行で描く。w に収まらなければ、はみ出すぶんを「…」にする。
func drawLabel(p *ui.Painter, str string, x, y, w float32, c s.Color) {
	l := p.ShapeText(str, clipLabel, 0)
	if l.Width <= w {
		p.Text(l, x, y, c)
		return
	}
	r := []rune(str)
	lo, hi := 0, len(r) // r[:lo] に「…」を足すと収まる、r[:hi] では収まらない
	for lo+1 < hi {
		mid := (lo + hi) / 2
		if p.ShapeText(string(r[:mid])+"…", clipLabel, 0).Width <= w {
			lo = mid
		} else {
			hi = mid
		}
	}
	p.Text(p.ShapeText(string(r[:lo])+"…", clipLabel, 0), x, y, c)
}

func abs32(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}

func rulerLabel(t, step float64) string {
	if step < 1 {
		return fmt.Sprintf("%d:%05.2f", int(t)/60, math.Mod(t, 60))
	}
	return fmt.Sprintf("%d:%02d", int(t)/60, int(t)%60)
}

func firstString(i *model.TextInstance, t *model.TextTemplate) string {
	for _, d := range t.Props {
		if d.Type == model.PropString {
			if v, ok := i.Value(d.Key, *t); ok && v.String != "" {
				return v.String
			}
		}
	}
	return ""
}
