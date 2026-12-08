package studio

import (
	"fmt"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/hashrock/nanovid-go/internal/icons"

	"github.com/hashrock/nanovid-go/editor"
	"github.com/hashrock/nanovid-go/model"
)

// assetDrag は素材の一覧からタイムラインへ運ぶもの。
type assetDrag struct{ ID string }

// templateDrag はテンプレートの一覧からタイムラインへ運ぶもの。
type templateDrag struct{ ID string }

// library は左の列。素材とテンプレートの一覧。
func (st *Studio) library() {
	tab := ui.NewSignal(0)
	ui.Column().Style(s.Width(220), s.Height(s.Fill), panel).Children(func() {
		ui.Segmented(tab, "素材", "テロップ").Style(s.Margin(8))
		ui.Dynamic(func() {
			if tab.Get() == 0 {
				st.assetList()
			} else {
				st.templateList()
			}
		})
	}).OnFileDrop(func(files []string) { st.importFiles(files, false) })
}

func (st *Studio) assetList() {
	ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Gap(4), s.Padding(0, 8, 8, 8)).Children(func() {
		icons.Button(icons.Import, "素材を読み込む…").Style(s.Width(s.Fill), s.Justify(s.Center)).OnClick(st.importDialog)
		ui.Text("ここかタイムラインにファイルをドロップしても読み込める。タイムラインへドラッグして置く。").Style(muted)
		ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
				ui.Dynamic(func() {
					p := st.project()
					if len(p.Assets) == 0 {
						ui.Text("（まだ無い）").Style(muted)
					}
					for _, a := range p.Assets {
						id := a.ID
						ui.Row().Style(s.Width(s.Fill), s.Padding(6), s.Gap(4), s.Radius(6), s.Background(s.Palette.Background), s.Align(s.Center), s.Cursor(s.CursorGrab)).Children(func() {
							ui.Icon(kindIcon(a.Kind)).Style(s.Width(16), s.Height(16), s.TextColor(s.Palette.TextMuted), s.MarginRight(2))
							ui.Column().Style(s.Grow(1)).Children(func() {
								ui.Text(a.DisplayName).Style(s.FontSize(12))
								ui.Text(assetInfo(&a)).Style(muted, tabular)
							})
							icons.IconButton(icons.Append, "並べる").Tooltip("種類の合うトラックの末尾に並べる").Style(smallButton).OnClick(func() {
								if a := st.St.Project.Asset(id); a != nil {
									st.St.AppendAtEnd([]model.Asset{*a})
								}
							})
							if st.St.IsRecording(a) {
								icons.IconButton(icons.Export, "書き出す…").Tooltip("録音の WAV をプロジェクトの外へ写す").Style(smallButton).
									OnClick(func() { st.exportRecordingsDialog([]string{id}) })
							}
						}).Drag(assetDrag{ID: id}).Label(a.DisplayName)
					}
				})
			})
		})
	})
}

// smallButton は一覧の行の小さなアイコンボタン。
var smallButton = s.Of(s.Padding(4), s.FontSize(13))

// kindIcon は素材の種類のアイコン。
func kindIcon(k model.AssetKind) *ui.SVG {
	switch k {
	case model.AssetAudio:
		return icons.Audio
	case model.AssetImage:
		return icons.Image
	}
	return icons.Video
}

func assetInfo(a *model.Asset) string {
	kind := map[model.AssetKind]string{model.AssetVideo: "映像", model.AssetAudio: "音", model.AssetImage: "画像"}[a.Kind]
	if a.Kind == model.AssetImage && a.NaturalSize != nil {
		return fmt.Sprintf("%s・%.0f×%.0f", kind, a.NaturalSize.W, a.NaturalSize.H)
	}
	if a.NaturalSize != nil {
		return fmt.Sprintf("%s・%s・%.0f×%.0f", kind, clock(a.Duration), a.NaturalSize.W, a.NaturalSize.H)
	}
	return fmt.Sprintf("%s・%s", kind, clock(a.Duration))
}

func (st *Studio) templateList() {
	ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Gap(4), s.Padding(0, 8, 8, 8)).Children(func() {
		ui.Text("タイムラインへドラッグするか、ボタンで再生ヘッドの位置に置く。").Style(muted)
		ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
				ui.Dynamic(func() {
					p := st.project()
					for _, t := range p.TextTemplates {
						id := t.ID
						ui.Row().Style(s.Width(s.Fill), s.Padding(6), s.Gap(4), s.Radius(6), s.Background(s.Palette.Background), s.Align(s.Center), s.Cursor(s.CursorGrab)).Children(func() {
							ui.Icon(icons.Text).Style(s.Width(16), s.Height(16), s.TextColor(s.Palette.TextMuted), s.MarginRight(2))
							ui.Text(t.Name).Style(s.Grow(1), s.FontSize(12))
							icons.IconButton(icons.Plus, "置く").Tooltip("再生ヘッドの位置に置く").Style(smallButton).OnClick(func() { st.addText(id) })
							icons.IconButton(icons.More, "メニュー").Style(smallButton).Menu(func(m *ui.Menu) {
								m.Item("編集…").OnClick(func() { st.templates.Edit(id) })
								m.Item("複製").OnClick(func() { st.St.DuplicateTemplate(id) })
								m.Item("消す").Danger().OnClick(func() { st.St.RemoveTemplate(id) })
							}).Label(t.Name + " のメニュー")
						}).Drag(templateDrag{ID: id}).Label(t.Name)
					}
				})
			})
		})
	})
}

// addText はテンプレートのテキストを再生ヘッドに置く。置き先は選んでいるトラックか、
// 「テロップ」のような映像トラックのうち、そこが空いているもの（無ければいちばん前面）。
func (st *Studio) addText(templateID string) {
	p := &st.St.Project
	at := st.St.Playhead
	target := ""
	if i := st.St.TrackIndex(st.St.SelectedTrack); i >= 0 && p.Tracks[i].Kind == model.TrackVideo && !p.Tracks[i].IsLocked {
		target = p.Tracks[i].ID
	}
	if target == "" {
		for _, l := range lanes(p) {
			if l.Kind != model.TrackVideo || l.IsLocked {
				continue
			}
			free := true
			for _, c := range l.Clips {
				if c.Start < at+3 && c.End() > at {
					free = false
				}
			}
			if free {
				target = l.ID
				break
			}
		}
	}
	if target == "" {
		st.St.AddTrack(model.TrackVideo)
		target = p.Tracks[len(p.Tracks)-1].ID
	}
	st.St.AddTextClip(templateID, target, at, 3)
}

func (st *Studio) laneAt(y float32) *model.Track {
	ls := lanes(&st.St.Project)
	i := int((y - rulerH) / rowH)
	if y < rulerH || i < 0 || i >= len(ls) {
		return nil
	}
	return ls[i]
}

func (st *Studio) dropAsset(a assetDrag, x, y float32) {
	asset := st.St.Project.Asset(a.ID)
	if asset == nil {
		return
	}
	t := st.laneAt(y)
	want := model.TrackVideo
	if asset.Kind == model.AssetAudio {
		want = model.TrackAudio
	}
	if t == nil || t.Kind != want {
		// 種類の合わないトラックに落としたら、合う最初のトラックへ。
		t = nil
		for _, l := range lanes(&st.St.Project) {
			if l.Kind == want && !l.IsLocked {
				t = l
				break
			}
		}
	}
	if t == nil {
		st.St.AddTrack(want)
		t = &st.St.Project.Tracks[len(st.St.Project.Tracks)-1]
	}
	st.St.AddMediaClip(a.ID, t.ID, st.tOf(x))
}

func (st *Studio) dropTemplate(d templateDrag, x, y float32) {
	t := st.laneAt(y)
	if t == nil || t.Kind != model.TrackVideo {
		st.St.Playhead = st.tOf(x)
		st.addText(d.ID)
		return
	}
	st.St.AddTextClip(d.ID, t.ID, st.tOf(x), 3)
}

func (st *Studio) importDialog() {
	h := st.o.Host
	if h == nil {
		return
	}
	h.OpenFiles("素材を読み込む", []string{"mp4", "mov", "m4v", "wav", "mp3", "m4a", "aac", "png", "jpg", "jpeg", "gif"}, true, func(files []string) {
		st.importFiles(files, false)
	})
}

// importFiles は素材を調べて登録する。appendAtEnd なら末尾に並べる。
// 調べるのは別のゴルーチン（映像を開くので少しかかる）。
func (st *Studio) importFiles(files []string, appendAtEnd bool) {
	var paths []string
	for _, f := range files {
		if editor.Importable(f) {
			paths = append(paths, f)
		}
	}
	if len(paths) == 0 {
		if len(files) > 0 {
			st.fail("読み込めない", fmt.Errorf("映像・音・画像のファイルではない"))
		}
		return
	}
	// iPad では、次に開いたときにも読めるよう素材ごとにブックマークを持たせる。
	marks := map[string][]byte{}
	if h := st.o.Host; h != nil {
		for _, p := range paths {
			if b := h.Bookmark(p); b != nil {
				marks[p] = b
			}
		}
	}
	c := st.ctx
	go func() {
		var assets []model.Asset
		var errs []error
		for _, p := range paths {
			a, err := editor.Probe(p)
			if err != nil {
				errs = append(errs, err)
				continue
			}
			if b := marks[p]; b != nil {
				a.Bookmark = b
			}
			assets = append(assets, a)
		}
		c.Post(func() {
			for _, err := range errs {
				st.fail("読み込めない", err)
			}
			got := st.St.AddAssets(assets)
			if appendAtEnd {
				st.St.AppendAtEnd(got)
			}
		})
	}()
}
