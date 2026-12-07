// Package studio は編集の画面。上にプレビューとインスペクタ、下にタイムライン。
//
// 状態は editor.Store が持ち、画面はその変更（Changed）で rev を進めて描き直す。
// プレビューはプロジェクトが変わるたびに、少し待ってから作り直す（ドラッグ中に何度も作らない）。
package studio

import (
	"fmt"
	"path/filepath"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/hashrock/nanovid-go/editor"
	"github.com/hashrock/nanovid-go/internal/macav"
	"github.com/hashrock/nanovid-go/model"
	"github.com/hashrock/nanovid-go/preview"
	"github.com/hashrock/nanovid-go/render"
)

// Options は画面の作り方。
type Options struct {
	// Mute はプレビューの音を鳴らさない（試験用）。
	Mute bool
	// Preview はプレビューの作り方（幅・音の有無は上の欄が優先）。
	Preview preview.Options
	// Recorder はマイクの録音。nil なら録音の操作を出さない（macOS 以外など）。
	Recorder macav.Recorder
	// Transcriber は端末内の書き起こし。nil なら字幕の自動生成を出さない（macOS 26 より前など）。
	Transcriber macav.Transcriber
	// PreviewWidth はプレビューを描く幅（0 なら 960）。
	PreviewWidth int
	// RebuildDelay はプロジェクトが変わってからプレビューを作り直すまで（0 なら 150ms）。
	RebuildDelay time.Duration
	// Host はファイルのパネルなど、OS に頼むこと。nil なら何もしない。
	Host Host
	// ExportCommand は書き出し役を起こすコマンド（exportjob.Arg を足して起こす）。
	// アプリは自分自身を渡す。
	ExportCommand []string
}

// Host は画面から OS に頼むこと（アプリが渡す。試験では差し替える）。
type Host interface {
	OpenFiles(title string, exts []string, multiple bool) []string
	SaveFile(title, name string, exts []string) string
	// ChooseFolder はフォルダを選んでもらう。やめたら ""。
	ChooseFolder(title string) string
	// Confirm は message を出して、ok のボタンかキャンセルかを尋ねる。
	Confirm(message, detail, ok string) bool
	OpenProject(path string)
	NewProject()
}

// Studio は 1 つのプロジェクトの編集画面。
type Studio struct {
	St *editor.Store
	o  Options

	// rev は何かが変わるたびに進む（選択・再生ヘッドも）。画面はこれを読んで描き直す。
	rev *ui.Signal[int]
	// playhead は再生ヘッド（秒）。再生中は毎コマ動くので rev とは分ける。
	playhead *ui.Signal[float64]
	// prev はいまのプレビュー。クリップが無いなど作れなければ nil。
	prev       *ui.Signal[*preview.Preview]
	previewErr *ui.Signal[string]
	cache      *render.Cache

	builtVersion int
	cancelBuild  func()
	building     int // 作り直しの通し番号（古い結果を捨てる）

	// busy は時間のかかる作業（書き出し・無音カット）の説明。空なら何もしていない。
	busy     *ui.Signal[string]
	progress *ui.Signal[float64]
	cancel   func()

	// タイムラインの見え方。
	zoom       *ui.Signal[float64] // 1 秒あたりの DIP
	scrollX    *ui.Signal[float64] // 左端の秒
	lanesWidth float32             // 最後に描いた幅
	bottomTab  *ui.Signal[int]     // 下段: 0 タイムライン、1 字幕
	rec        *recorder           // マイクの録音
	locale     *ui.Signal[string]  // 字幕の自動生成の言語

	templates *templateEditor

	ctx *ui.Context
}

// New は編集の画面を用意する（まだ載せない）。
func New(st *editor.Store, o Options) *Studio {
	if o.PreviewWidth == 0 {
		o.PreviewWidth = 960
	}
	if o.RebuildDelay == 0 {
		o.RebuildDelay = 150 * time.Millisecond
	}
	return &Studio{
		St: st, o: o,
		rev:        ui.NewSignal(0),
		playhead:   ui.NewSignal(st.Playhead),
		prev:       ui.NewSignal[*preview.Preview](nil),
		previewErr: ui.NewSignal(""),
		cache:      render.NewCache(),
		busy:       ui.NewSignal(""),
		progress:   ui.NewSignal(0.0),
		zoom:       ui.NewSignal(80.0),
		scrollX:    ui.NewSignal(0.0),
		bottomTab:  ui.NewSignal(0),
		rec:        newRecorder(),
		locale:     ui.NewSignal("ja-JP"),
	}
}

// Title はウィンドウの題（未保存なら印をつける）。
func (st *Studio) Title() string {
	st.rev.Get()
	name := st.St.Project.Name
	if name == "" {
		name = filepath.Base(st.St.Path)
	}
	if st.St.Dirty {
		return name + " — 編集済み"
	}
	return name
}

// bump は画面に変更を知らせる。
func (st *Studio) bump() { st.rev.Set(st.rev.Peek() + 1) }

// Close はプレビューと作業を止める。
func (st *Studio) Close() {
	if st.rec.on.Peek() && st.rec.r != nil {
		st.rec.r.Close() // 録ったところまではファイルに残る
		st.rec.on.Set(false)
	}
	if st.cancelBuild != nil {
		st.cancelBuild()
	}
	if st.cancel != nil {
		st.cancel()
	}
	if p := st.prev.Peek(); p != nil {
		p.Close()
		st.prev.Set(nil)
	}
}

// MARK: - 再生ヘッドとプレビュー

// SetPlayhead は再生ヘッドを動かし、プレビューをそのコマへ。
func (st *Studio) SetPlayhead(sec float64) {
	sec = st.St.Project.Canvas.Snap(max(0, sec))
	st.St.Playhead = sec
	st.playhead.Set(sec)
	if p := st.prev.Peek(); p != nil {
		if f := p.FrameOf(sec); f != ui.Untrack(p.Current) {
			p.Pause()
			p.Seek(f)
		}
	}
}

// Playhead はいまの再生ヘッド（秒）。バインディングから読むと追従する。
func (st *Studio) Playhead() float64 { return st.playhead.Get() }

// TogglePlay は再生と一時停止。
func (st *Studio) TogglePlay() {
	if p := st.prev.Peek(); p != nil {
		p.Toggle()
	}
}

// Step はコマ送り。
func (st *Studio) Step(n int) {
	fd := st.St.Project.Canvas.FrameDuration()
	if p := st.prev.Peek(); p != nil {
		p.Pause()
	}
	st.SetPlayhead(st.St.Playhead + float64(n)*fd)
}

// scheduleRebuild はプロジェクトが変わったら、少し待ってプレビューを作り直す。
func (st *Studio) scheduleRebuild() {
	if st.St.Version == st.builtVersion && st.prev.Peek() != nil {
		return
	}
	if st.cancelBuild != nil {
		st.cancelBuild()
	}
	st.cancelBuild = st.ctx.After(st.o.RebuildDelay, st.rebuild)
}

// rebuild はプレビューを作り直す。素材を開くのは別のゴルーチンで、できたら差し替える。
func (st *Studio) rebuild() {
	st.cancelBuild = nil
	st.builtVersion = st.St.Version
	st.building++
	n := st.building
	proj := st.St.Project.Clone()
	base := st.St.Base
	c := st.ctx
	go func() {
		r, err := render.NewWith(proj, base, render.Options{Cache: st.cache, NoSounds: true})
		c.Post(func() {
			if n != st.building {
				return // もっと新しい作り直しが走っている
			}
			old := st.prev.Peek()
			if err != nil {
				if old != nil {
					old.Close()
				}
				st.prev.Set(nil)
				st.previewErr.Set(err.Error())
				return
			}
			po := st.o.Preview
			po.Width, po.Mute = st.o.PreviewWidth, st.o.Mute || po.Mute
			p, err := preview.New(r, po)
			if err != nil {
				st.previewErr.Set(err.Error())
				return
			}
			p.SeekNow(p.FrameOf(st.St.Playhead))
			if old != nil {
				old.Close()
			}
			st.previewErr.Set("")
			st.prev.Set(p)
		})
	}()
}

// RebuildNow は待たずにプレビューを作り直す（試験用）。
func (st *Studio) RebuildNow() { st.rebuild() }

// MARK: - 画面

var (
	muted   = s.Of(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
	heading = s.Of(s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(s.Palette.TextMuted))
	tabular = s.FontFeatures("tnum")
	panel   = s.Of(s.Background(s.Palette.Surface))
)

// View は編集の画面全体。
func (st *Studio) View() {
	st.ctx = ui.Current()
	st.St.Changed = func() {
		st.bump()
		if st.St.Playhead != st.playhead.Peek() {
			st.SetPlayhead(st.St.Playhead)
		}
		st.scheduleRebuild()
	}
	ui.OnCleanup(st.Close)
	ui.OnCleanup(func() { SharedMCP().Detach(st) })
	SharedMCP().Attach(st)
	// 前に出た画面を MCP の相手にする。
	ui.Watch(func() bool { return st.ctx.WindowActive().Get() }, func(on, _ bool) {
		if on {
			SharedMCP().Attach(st)
		}
	})
	st.rebuild()

	// 再生ヘッドをプレビューに付いていかせる（再生中と、プレビューの操作でコマが動いたとき）。
	// 再生ヘッドは書き出す範囲の外にも置け、そのときプレビューは範囲の端のコマを映すので、
	// プレビューのコマが再生ヘッドのコマと同じなら動かさない。
	ui.Watch(func() int {
		p := st.prev.Get()
		if p == nil {
			return -1
		}
		return p.Current()
	}, func(f, _ int) {
		p := st.prev.Peek()
		if f < 0 || p == nil || p.FrameOf(st.playhead.Peek()) == f {
			return
		}
		t := p.TimelineTime(f)
		st.St.Playhead = t
		st.playhead.Set(t)
	})

	st.shortcuts()
	st.templates = st.newTemplateEditor()
	st.templates.View()
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		st.toolbar()
		ui.Divider()
		ui.Row().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(200)).Children(func() {
			st.library()
			ui.Column().Style(s.Grow(1), s.Height(s.Fill)).Children(func() {
				ui.Dynamic(func() {
					p := st.prev.Get()
					if p == nil {
						ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Background(s.Hex("#000000")), s.Align(s.Center), s.Justify(s.Center), s.Gap(6)).Children(func() {
							ui.Text("プレビュー").Style(s.TextColor(s.Hex("#888888")))
							ui.Text(st.previewErr.Get).Style(s.FontSize(12), s.TextColor(s.Hex("#888888")))
						})
						return
					}
					p.Attach()
					p.VideoView()
					p.Transport()
				})
			})
			st.inspector()
		})
		ui.Divider()
		st.timelineView()
		st.statusBar()
	})
}

func (st *Studio) statusBar() {
	ui.Row().Style(s.Width(s.Fill), s.Padding(4, 12), s.Gap(12), s.Align(s.Center), panel).Children(func() {
		ui.Text(func() string {
			st.rev.Get()
			p := &st.St.Project
			c := p.Canvas
			return fmt.Sprintf("%d×%d・%dfps・書き出す範囲 %s – %s（%s）", c.Width, c.Height, c.FPS,
				clock(p.OutputStart()), clock(p.OutputEnd()), clock(p.Duration()))
		}).Style(muted, tabular)
		ui.Spacer()
		ui.Text(func() string {
			st.rev.Get()
			return st.St.Message
		}).Style(s.FontSize(12), s.TextColor(s.Palette.Danger))
		ui.Show(func() bool { return st.busy.Get() != "" }, func() {
			ui.Text(st.busy.Get).Style(muted)
			ui.ProgressBar(st.progress).Style(s.Width(160))
			ui.Button("やめる").OnClick(func() {
				if st.cancel != nil {
					st.cancel()
				}
			})
		})
	})
}

// clock は秒を「分:秒.百分の一」に。
func clock(sec float64) string {
	cs := int(sec*100 + 0.5)
	return fmt.Sprintf("%02d:%02d.%02d", cs/6000, cs/100%60, cs%100)
}

// project はいまのプロジェクト（バインディングから読むと変更に追従する）。
func (st *Studio) project() *model.Project {
	st.rev.Get()
	return &st.St.Project
}
