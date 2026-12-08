package studio

import (
	"fmt"
	"math"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/hashrock/nanovid-go/internal/icons"
)

// 窓の枠：タイトルバーとタイムラインの見出し。Swift 版にならい、操作は少なく、
// ボタンは触れるまで地も枠も描かない（ui.Toolbar）。編集の操作は見出しの「…」と右クリックに。

const titleBarH = 38

// titleBar は窓のタイトルバー（システムの題の代わりに描く）。左に素材の欄の切り替えと
// プロジェクト名（押すとファイルのメニュー）、右に書き出しとインスペクタの切り替え。
func (st *Studio) titleBar() {
	bar := st.ctx.TitleBar()
	ui.Toolbar(func() {
		toggle := func(svg *ui.SVG, label string, on *ui.Signal[bool]) {
			icons.IconButton(svg, label).Checked(on).OnClick(func() { on.Set(!on.Peek()) }).
				Style(s.Checked(s.Background(s.Palette.Accent.Alpha(0.16)), s.TextColor(s.Palette.Accent)))
		}
		toggle(icons.Library, "素材の欄（⌘1）", st.showLibrary)
		ui.Button("").Label("ファイル").Tooltip("ファイルの操作").Children(func() {
			ui.Text(st.Title).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.NoWrap(true), s.MaxLines(1))
			ui.Icon(icons.Chevron).Style(s.Width(12), s.Height(12), s.TextColor(s.Palette.TextMuted))
		}).Menu(st.fileMenu)
		ui.Spacer()
		ui.Show(st.mcpOn.Get, func() {
			ui.Icon(icons.AI).Style(s.Width(15), s.Height(15), s.TextColor(s.Palette.Accent)).
				Label("AI 操作を受け付け中").Tooltip("AI 操作（MCP）を受け付けている")
		})
		ui.Show(func() bool { return st.busy.Get() != "" }, func() {
			ui.ProgressBar(st.progress).Label(st.busy.Get).Style(s.Width(80))
		})
		icons.IconButton(icons.Share, "書き出す…").Tooltip("動画を書き出す（⌘E）").OnClick(st.exportVideo).
			Disabled(func() bool { return st.busy.Get() != "" })
		toggle(icons.Inspector, "インスペクタ（⌘2）", st.showInspector)
	}).Label("ウィンドウの操作").DragWindow().Style(s.Width(s.Fill), s.Gap(4), s.Align(s.Center), s.Dynamic(func() s.Attr {
		b := bar.Get()
		return s.Of(s.Height(max(b.Height, titleBarH)), s.Padding(0, b.Right+10, 0, b.Left+10))
	}))
	ui.Divider()
}

// timelineBar はタイムラインの見出し：表示の切り替え、再生、時刻、録音、分割と選んだものの操作、
// 「…」（あまり使わない操作）、拡大縮小。
func (st *Studio) timelineBar() {
	S := st.St
	ui.Toolbar(func() {
		ui.Segmented(st.bottomTab, "タイムライン", "字幕").Style(s.FontSize(12))
		sep()
		st.transport()
		sep()
		st.recordControl()
		icons.IconButton(icons.Split, "分割").Tooltip("再生ヘッドで切る（S）").OnClick(S.SplitAtPlayhead)
		// ツールバーが触れるまで地を描かないのは直下の子だけなので、Show で包まず Hidden で隠す。
		// ただし組み立てたときに隠れていたものは地が残るので、quiet で同じ見た目にする。
		noSelection := func() bool { st.rev.Get(); return len(S.Selected) == 0 }
		icons.IconButton(icons.Copy, "複製").Tooltip("複製（D）").OnClick(S.DuplicateSelection).Hidden(noSelection).Style(quiet)
		icons.IconButton(icons.Trash, "削除").Tooltip("選んだクリップを消す（Delete）").OnClick(S.DeleteSelection).Hidden(noSelection).Style(quiet)
		notExtracting := func() bool { st.rev.Get(); return S.ExtractStart == nil }
		sep().Hidden(notExtracting)
		ui.Text(func() string {
			st.rev.Get()
			if S.ExtractStart == nil {
				return ""
			}
			return "切り抜き " + clock(*S.ExtractStart) + " から"
		}).Style(s.FontSize(12), s.TextColor(s.Hex("#c2410c")), tabular).Hidden(notExtracting)
		ui.Button("ここまで抜く").Tooltip("開始から再生ヘッドまでを抜いて詰める（W）").OnClick(S.ExtractMarked).Hidden(notExtracting).Style(quiet)
		icons.IconButton(icons.Close, "切り抜きをやめる").Tooltip("やめる（Esc）").OnClick(S.CancelExtract).Hidden(notExtracting).Style(quiet)
		if st.CanTranscribe() {
			st.autoSubtitlesMenu().Hidden(func() bool { return st.bottomTab.Get() != 1 })
		}
		ui.Spacer()
		icons.IconButton(icons.More, "その他の操作").Menu(st.editMenu)
		sep()
		st.zoomControl()
	}).Label("タイムラインの操作").Style(s.Width(s.Fill), s.Height(32), s.Padding(0, 10), s.Gap(4), s.Align(s.Center), panel)
}

// quiet はツールバーのボタンの見た目（触れるまで地も枠も描かない）。ui.Toolbar は組み立てたときに
// 見えているボタンにしか付けないので、あとから出るボタンにはこれを付ける。
var quiet = s.Of(s.Background(s.Transparent), s.BorderWidth(0), s.Hover(s.Background(s.Palette.SurfaceHover)))

// sep は見出しの区切り。
func sep() ui.Element {
	return ui.Divider().Style(s.Height(14), s.Margin(0, 4))
}

// transport は再生の操作と時刻。
func (st *Studio) transport() {
	noPreview := func() bool { return st.prev.Get() == nil }
	icons.IconButton(icons.StepBack, "前のコマ").Tooltip("前のコマ（←）").OnClick(func() { st.Step(-1) }).Disabled(noPreview)
	playing := func() bool {
		p := st.prev.Get()
		return p != nil && p.Player.IsPlaying()
	}
	ui.Button("").Label(func() string {
		if playing() {
			return "一時停止"
		}
		return "再生"
	}).Tooltip("再生・一時停止（Space）").OnClick(st.TogglePlay).Disabled(noPreview).Children(func() {
		ui.Icon(func() *ui.SVG {
			if playing() {
				return icons.Pause
			}
			return icons.Play
		})
	})
	icons.IconButton(icons.StepForward, "次のコマ").Tooltip("次のコマ（→）").OnClick(func() { st.Step(1) }).Disabled(noPreview)
	ui.Text(func() string {
		st.rev.Get()
		return fmt.Sprintf("%s / %s", clock(st.playhead.Get()), clock(st.St.Project.OutputEnd()))
	}).Label("再生ヘッドの位置").Style(s.FontSize(12), tabular, s.MarginLeft(4), s.NoWrap(true))
}

// zoomControl は拡大縮小（スライダーは 1 秒あたりの幅を対数で動かす）。
func (st *Studio) zoomControl() {
	level := ui.NewSignal(math.Log(st.zoom.Peek()))
	ui.Watch(st.zoom.Get, func(z, _ float64) {
		if math.Abs(math.Log(z)-level.Peek()) > 1e-9 {
			level.Set(math.Log(z))
		}
	})
	ui.Watch(level.Get, func(v, _ float64) {
		if z := math.Exp(v); math.Abs(z-st.zoom.Peek()) > 1e-6 {
			st.zoomTo(z)
		}
	})
	small := s.Of(s.Width(12), s.Height(12))
	ui.Button("").Label("縮小").Tooltip("縮小（-）").OnClick(func() { st.zoomBy(0.8, -1) }).Children(func() {
		ui.Icon(icons.Minus).Style(small)
	})
	ui.Slider(level, math.Log(minZoom), math.Log(maxZoom)).Label("拡大率").Style(s.Width(90))
	ui.Button("").Label("拡大").Tooltip("拡大（=）").OnClick(func() { st.zoomBy(1.25, -1) }).Children(func() {
		ui.Icon(icons.Plus).Style(small)
	})
	icons.IconButton(icons.Fit, "全体を表示").Tooltip("全体が収まるまで縮小（F）").OnClick(st.zoomToFit)
}
