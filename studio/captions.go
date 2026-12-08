package studio

import (
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/hashrock/nanovid-go/internal/icons"

	"github.com/hashrock/nanovid-go/model"
)

// captionsView は下段の「字幕」タブ。テキストクリップを出る順に並べ、その場で打ち替える
// （Swift 版の TextClipsPane と同じく、モーダルにせずプレビューを見ながら打つ）。
func (st *Studio) captionsView() {
	// 並び（クリップの ID と順）が変わったときだけ組み直す。文字の変更では組み直さない。
	shape := ui.NewSignal("")
	ui.Watch(func() string {
		st.rev.Get()
		var ids []string
		for _, c := range textClips(&st.St.Project) {
			ids = append(ids, c.ID)
		}
		return strings.Join(ids, ",")
	}, func(v, _ string) { shape.Set(v) })

	ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Padding(8, 12), s.Gap(4)).Children(func() {
			ui.Dynamic(func() {
				shape.Get()
				clips := ui.Untrack(func() []*model.Clip { return textClips(&st.St.Project) })
				if len(clips) == 0 {
					ui.Text("テキストのクリップはまだありません。左の「テロップ」から置けます。").Style(muted)
					return
				}
				for _, c := range clips {
					st.captionRow(c.ID)
				}
			})
		})
	})
}

func textClips(p *model.Project) []*model.Clip {
	var out []*model.Clip
	for ti := range p.Tracks {
		for ci := range p.Tracks[ti].Clips {
			if p.Tracks[ti].Clips[ci].Content.Text != nil {
				out = append(out, &p.Tracks[ti].Clips[ci])
			}
		}
	}
	slices.SortStableFunc(out, func(a, b *model.Clip) int {
		switch {
		case a.Start < b.Start:
			return -1
		case a.Start > b.Start:
			return 1
		}
		return 0
	})
	return out
}

// mainKey はクリップの文言の props（テンプレートの最初の文字列）。
func mainKey(p *model.Project, c *model.Clip) (string, *model.TextTemplate) {
	t := p.Template(c.Content.Text.TemplateID)
	if t == nil {
		return "", nil
	}
	for _, d := range t.Props {
		if d.Type == model.PropString {
			return d.Key, t
		}
	}
	return "", t
}

func (st *Studio) captionRow(id string) {
	S := st.St
	cur := func() *model.Clip {
		if c := S.Clip(id); c != nil {
			return c
		}
		return &model.Clip{Content: model.ClipContent{Text: &model.TextInstance{}}}
	}
	key, tmpl := mainKey(&S.Project, cur())
	ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center), s.Padding(4), s.Radius(6), s.Dynamic(func() s.Attr {
		st.rev.Get()
		if S.Selected[id] {
			return s.Background(s.Palette.Accent.Alpha(0.12))
		}
		ph := st.playhead.Get()
		if c := cur(); ph >= c.Start && ph < c.End() {
			return s.Background(s.Palette.Surface)
		}
		return s.Of()
	})).Children(func() {
		ui.Button(func() string { st.rev.Get(); return clock(cur().Start) }).Style(tabular, s.Width(92)).
			Tooltip("ここへ再生ヘッドを動かして選ぶ").OnClick(func() {
			st.SetPlayhead(cur().Start)
			S.Select(id, false)
		})
		ui.Text(func() string { st.rev.Get(); return clock(cur().Duration) }).Style(muted, tabular, s.Width(64))
		name := "（テンプレートが無い）"
		if tmpl != nil {
			name = tmpl.Name
		}
		ui.Text(name).Style(muted, s.Width(110), s.MaxLines(1))
		if key == "" {
			ui.Text("（文字の項目が無い）").Style(muted)
			return
		}
		text := field(st, func() string {
			c := cur()
			if t := S.Project.Template(c.Content.Text.TemplateID); t != nil {
				v, _ := c.Content.Text.Value(key, *t)
				return v.String
			}
			return ""
		}, func(v string) {
			S.SetTextPropOn(map[string]bool{id: true}, key, model.StringValue(v), "caption:"+id)
		})
		ui.TextInput(text).Label("字幕の文言").Style(s.Grow(1))
		icons.IconButton(icons.More, "字幕のメニュー").Style(smallButton).Menu(func(m *ui.Menu) {
			m.Item("複製").OnClick(func() { S.Select(id, false); S.DuplicateSelection() })
			m.Item("消す").Danger().OnClick(func() { S.Select(id, false); S.DeleteSelection() })
		}).Label("字幕のメニュー")
	})
}
