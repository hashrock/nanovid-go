package studio

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/hashrock/nanovid-go/internal/icons"

	"github.com/hashrock/nanovid-go/editor"
	"github.com/hashrock/nanovid-go/internal/exportjob"
	"github.com/hashrock/nanovid-go/model"
	"github.com/hashrock/nanovid-go/render"
)

// shortcuts は編集のキー操作。Swift 版のタイムラインと同じ割り当て。
// 文字の入力中は入力欄が先に取るので、ここに来るのは入力していないときだけ。
func (st *Studio) shortcuts() {
	S := st.St
	ui.Shortcut(0, ui.KeySpace, st.TogglePlay)
	ui.Shortcut(0, ui.KeyK, st.TogglePlay)
	ui.Shortcut(ui.Cmd, ui.KeyK, st.TogglePlay)
	ui.Shortcut(0, ui.KeyLeft, func() { st.Step(-1) })
	ui.Shortcut(0, ui.KeyRight, func() { st.Step(1) })
	ui.Shortcut(ui.Shift, ui.KeyLeft, func() { st.Step(-10) })
	ui.Shortcut(ui.Shift, ui.KeyRight, func() { st.Step(10) })
	ui.Shortcut(0, ui.KeyJ, func() { st.SetPlayhead(S.Playhead - 1) })
	ui.Shortcut(0, ui.KeyL, func() { st.SetPlayhead(S.Playhead + 1) })
	ui.Shortcut(0, ui.KeyHome, func() { st.SetPlayhead(S.Project.OutputStart()) })
	ui.Shortcut(0, ui.KeyEnd, func() { st.SetPlayhead(S.Project.Canvas.LastFrameStart(S.Project.OutputEnd())) })

	ui.Shortcut(0, ui.KeyS, S.SplitAtPlayhead)
	ui.Shortcut(ui.Cmd, ui.KeyB, S.SplitAtPlayhead)
	ui.Shortcut(0, ui.KeyD, S.DuplicateSelection)
	ui.Shortcut(0, ui.KeyQ, S.MarkExtractStart)
	ui.Shortcut(0, ui.KeyW, S.ExtractMarked)
	ui.Shortcut(0, ui.KeyBackspace, S.DeleteSelection)
	ui.Shortcut(0, ui.KeyDelete, S.DeleteSelection)
	ui.Shortcut(ui.Cmd|ui.Alt, ui.KeyBackspace, S.RippleDeleteSelection)
	ui.Shortcut(0, ui.KeyEscape, func() {
		if S.ExtractStart != nil {
			S.CancelExtract()
		} else {
			S.ClearSelection()
		}
	})
	ui.Shortcut(ui.Cmd, ui.KeyA, S.SelectAll)
	ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyA, S.ClearSelection)
	ui.Shortcut(ui.Cmd, ui.KeyZ, S.Undo)
	ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyZ, S.Redo)
	ui.Shortcut(ui.Cmd, ui.KeyC, st.copy)
	ui.Shortcut(ui.Cmd, ui.KeyX, func() { st.copy(); S.DeleteSelection() })
	ui.Shortcut(ui.Cmd, ui.KeyV, st.paste)
	ui.Shortcut(0, ui.KeyEqual, func() { st.zoomBy(1.25, -1) })
	ui.Shortcut(0, ui.KeyMinus, func() { st.zoomBy(0.8, -1) })
	ui.Shortcut(ui.Cmd, ui.KeyS, st.save)
	ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyS, st.saveAs)
	ui.Shortcut(ui.Cmd, ui.KeyE, st.exportVideo)
	ui.Shortcut(ui.Cmd, ui.KeyI, st.importDialog)
	if h := st.o.Host; h != nil {
		ui.Shortcut(ui.Cmd, ui.KeyO, func() {
			if p := h.OpenFiles("プロジェクトを開く", []string{"nanovid", "json"}, false); len(p) > 0 {
				h.OpenProject(p[0])
			}
		})
		ui.Shortcut(ui.Cmd, ui.KeyN, h.NewProject)
	}
}

func (st *Studio) toolbar() {
	S := st.St
	ui.Row().Style(s.Width(s.Fill), s.Padding(6, 10), s.Gap(6), s.Align(s.Center), panel).Children(func() {
		icons.MenuButton(icons.File, "ファイル", func(m *ui.Menu) {
			if h := st.o.Host; h != nil {
				m.Item("新規 (⌘N)").OnClick(h.NewProject)
				m.Item("開く… (⌘O)").OnClick(func() {
					if p := h.OpenFiles("プロジェクトを開く", []string{"nanovid", "json"}, false); len(p) > 0 {
						h.OpenProject(p[0])
					}
				})
			}
			m.Item("保存 (⌘S)").OnClick(st.save)
			m.Item("別名で保存… (⇧⌘S)").OnClick(st.saveAs)
			m.Separator()
			m.Item("素材を読み込む… (⌘I)").OnClick(st.importDialog)
			m.Separator()
			m.Item("動画を書き出す… (⌘E)").OnClick(st.exportVideo)
			m.Item("字幕を書き出す（SRT）…").OnClick(func() { st.exportSubtitles("srt") })
			m.Item("字幕を書き出す（WebVTT）…").OnClick(func() { st.exportSubtitles("vtt") })
			if st.CanRecord() {
				m.Separator()
				label := "マイクから録音"
				if st.rec.on.Peek() {
					label = "録音を停止"
				}
				m.Item(label).OnClick(st.ToggleRecording)
				m.Item("録音をすべて書き出す…").OnClick(func() { st.exportRecordingsDialog(nil) })
			}
		})
		icons.IconButton(icons.Undo, "取り消す").Tooltip("取り消す（⌘Z）").OnClick(S.Undo).Disabled(func() bool { st.rev.Get(); return !S.CanUndo() })
		icons.IconButton(icons.Redo, "やり直す").Tooltip("やり直す（⇧⌘Z）").OnClick(S.Redo).Disabled(func() bool { st.rev.Get(); return !S.CanRedo() })
		ui.Divider().Style(s.Height(20))
		icons.Button(icons.Split, "分割").Tooltip("再生ヘッドで切る（S）").OnClick(S.SplitAtPlayhead)
		icons.Button(icons.Trash, "削除").Tooltip("選んだクリップを消す（Delete）").OnClick(S.DeleteSelection)
		icons.Button(icons.RippleDel, "詰めて削除").Tooltip("消して後ろを詰める（⌥⌘Delete）").OnClick(S.RippleDeleteSelection)
		icons.Button(icons.Pack, "詰める").Tooltip("選んだクリップの隙間をなくす").OnClick(S.PackSelection)
		ui.Divider().Style(s.Height(20))
		extractLabel := func() string {
			st.rev.Get()
			if S.ExtractStart != nil {
				return "ここまで抜く"
			}
			return "抜く範囲の開始"
		}
		ui.Button("").Label(extractLabel).Children(func() {
			ui.Icon(icons.Extract).Style(s.Width(15), s.Height(15))
			ui.Text(extractLabel).Style(s.NoWrap(true))
		}).Tooltip("Q で開始、W で開始から再生ヘッドまでを抜いて詰める").OnClick(func() {
			if S.ExtractStart != nil {
				S.ExtractMarked()
			} else {
				S.MarkExtractStart()
			}
		})
		icons.MenuButton(icons.Silence, "無音カット", func(m *ui.Menu) {
			m.Item("長い間だけ").OnClick(func() { st.cutSilence(editor.Gentle) })
			m.Item("ふつう").OnClick(func() { st.cutSilence(editor.Standard) })
			m.Item("短い間も").OnClick(func() { st.cutSilence(editor.Tight) })
		}).Disabled(func() bool { return st.busy.Get() != "" })
		ui.Spacer()
		mcpOn := ui.NewSignal(SharedMCP().Running())
		ui.Show(mcpOn, func() {
			ui.Text("● AI 操作を受け付け中").Style(s.FontSize(11), s.TextColor(s.Palette.Accent))
		})
		icons.MenuButton(icons.AI, "AI 操作", func(m *ui.Menu) {
			m.Item("AI から操作させる（MCP）").Checked(mcpOn.Peek()).OnClick(func() {
				if SharedMCP().Running() {
					SharedMCP().Stop()
					mcpOn.Set(false)
					st.ctx.Toast("MCP サーバを止めました")
					return
				}
				if err := SharedMCP().Start(); err != nil {
					st.fail("MCP サーバ", err)
					return
				}
				SharedMCP().Attach(st)
				mcpOn.Set(true)
				st.ctx.AddToast(ui.Toast{Title: "MCP サーバを始めました", Description: MCPEndpoint + "（このマシンからだけ届く）", Timeout: 8 * time.Second})
			})
			m.Item("入口の URL をコピー").OnClick(func() { st.ctx.WriteClipboard(MCPEndpoint) })
		}).Tooltip("Claude などの AI に、開いているプロジェクトを編集させる")
		st.recordControl()
		icons.PrimaryButton(icons.Export, "書き出す…").OnClick(st.exportVideo).Disabled(func() bool { return st.busy.Get() != "" })
	})
}

// MARK: - クリップボード

func (st *Studio) copy() {
	if t := st.St.CopyText(); t != "" {
		st.ctx.WriteClipboard(t)
	}
}

func (st *Studio) paste() {
	if pl := editor.ParsePayload(st.ctx.Clipboard().Text()); pl != nil {
		st.St.Paste(pl)
	}
}

// MARK: - 保存

func (st *Studio) save() {
	if st.St.Path == "" {
		st.saveAs()
		return
	}
	if err := st.St.Save(); err != nil {
		st.fail("保存できない", err)
		return
	}
	st.ctx.Toast("保存しました")
}

func (st *Studio) saveAs() {
	h := st.o.Host
	if h == nil {
		return
	}
	name := st.St.Project.Name
	if name == "" {
		name = "無題"
	}
	path := h.SaveFile("別名で保存", name+".nanovid", []string{"nanovid"})
	if path == "" {
		return
	}
	if filepath.Ext(path) != ".nanovid" && filepath.Ext(path) != ".json" {
		path += ".nanovid"
	}
	old := st.St.Path
	st.St.Path = path
	// 素材の相対パスは、保存先が変わっても読めるよう絶対パスにしておく。
	for i := range st.St.Project.Assets {
		a := &st.St.Project.Assets[i]
		a.Path = a.Resolve(st.St.Base)
	}
	st.St.Base = filepath.Dir(path)
	if st.St.Project.Name == "" {
		st.St.Project.Name = strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	}
	if err := st.St.Save(); err != nil {
		st.St.Path = old
		st.fail("保存できない", err)
		return
	}
	st.ctx.Toast("保存しました")
}

func (st *Studio) fail(what string, err error) {
	st.St.Message = fmt.Sprintf("%s: %v", what, err)
	st.bump()
	st.ctx.AddToast(ui.Toast{Title: what, Description: err.Error(), Type: "error"})
}

// MARK: - 時間のかかる作業

// run は fn を別のゴルーチンで走らせる。走っている間は busy に label を出す。
// fn は進み具合を report で知らせる（0…1）。終わったら done を画面のスレッドで呼ぶ。
func (st *Studio) run(label string, fn func(ctx context.Context, report func(float64)) error, done func(err error)) {
	if st.busy.Peek() != "" {
		done(errors.New("ほかの作業（" + st.busy.Peek() + "）が終わってから"))
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	st.cancel = cancel
	st.busy.Set(label)
	st.progress.Set(0)
	c := st.ctx
	var last time.Time
	report := func(v float64) {
		if time.Since(last) < 100*time.Millisecond && v < 1 {
			return
		}
		last = time.Now()
		c.Post(func() { st.progress.Set(v) })
	}
	go func() {
		err := fn(ctx, report)
		c.Post(func() {
			cancel()
			st.cancel = nil
			st.busy.Set("")
			done(err)
		})
	}()
}

func (st *Studio) exportVideo() {
	h := st.o.Host
	if h == nil || st.busy.Peek() != "" {
		return
	}
	name := st.St.Project.Name
	if name == "" {
		name = "無題"
	}
	path := h.SaveFile("動画を書き出す", name+".mp4", []string{"mp4", "mov"})
	if path == "" {
		return
	}
	st.ExportTo(path, nil)
}

// ExportTo は path へ動画を書き出す。終わったら done（nil でもよい）。
// 書き出しは別のプロセス（Options.ExportCommand）で走らせる。exportjob を参照。
func (st *Studio) ExportTo(path string, done func(error)) {
	if len(st.o.ExportCommand) == 0 {
		st.fail("書き出し", fmt.Errorf("書き出し役のコマンドが決まっていない"))
		return
	}
	req := exportjob.Request{Project: st.St.Project.Clone(), Base: st.St.Base, Out: path}
	var warnings []string
	st.run("書き出し中", func(ctx context.Context, report func(float64)) error {
		var err error
		warnings, err = exportjob.Run(ctx, st.o.ExportCommand, req, func(d, n int) { report(float64(d) / float64(max(1, n))) })
		if err == nil && len(warnings) > 0 {
			err = fmt.Errorf("%d 本のクリップを描かずに書き出した: %s", len(warnings), strings.Join(warnings, "、"))
		}
		return err
	}, func(err error) {
		switch {
		case errors.Is(err, context.Canceled):
			st.ctx.Toast("書き出しをやめました")
		case err != nil:
			st.fail("書き出し", err)
		default:
			st.ctx.Toast("書き出しました: " + filepath.Base(path))
		}
		if done != nil {
			done(err)
		}
	})
}

func (st *Studio) exportSubtitles(format string) {
	h := st.o.Host
	if h == nil {
		return
	}
	name := st.St.Project.Name
	if name == "" {
		name = "無題"
	}
	path := h.SaveFile("字幕を書き出す", name+"."+format, []string{format})
	if path == "" {
		return
	}
	cues := editor.Cues(&st.St.Project)
	text := editor.SRT(cues)
	if format == "vtt" {
		text = editor.VTT(cues)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		st.fail("字幕を書き出せない", err)
		return
	}
	st.ctx.Toast(fmt.Sprintf("字幕を %d 枚書き出しました", len(cues)))
}

// cutSilence はタイムラインの音を測って、無音を全トラックから抜く。
func (st *Studio) cutSilence(o editor.SilenceOptions) {
	st.CutSilence(o, func(removed float64, n int, err error) {
		switch {
		case errors.Is(err, context.Canceled):
		case err != nil:
			st.fail("無音カット", err)
		case n == 0:
			st.ctx.Toast("抜く無音はありませんでした")
		default:
			st.ctx.Toast(fmt.Sprintf("無音を %d か所、%.1f 秒抜きました（⌘Z で戻せます）", n, removed))
		}
	})
}

// CutSilence は無音を抜き、抜いた秒数と箇所の数を done に渡す（画面のスレッドで）。
// 測っている間に編集されたら、抜く場所がずれるので抜かない。
func (st *Studio) CutSilence(o editor.SilenceOptions, done func(removed float64, n int, err error)) {
	if st.St.Project.ContentEnd() <= 0 {
		done(0, 0, errors.New("タイムラインが空です"))
		return
	}
	proj := st.St.Project.Clone()
	version := st.St.Version
	base := st.St.Base
	var cuts []model.Range
	st.run("音を測っています", func(ctx context.Context, report func(float64)) error {
		r, err := render.NewWith(proj, base, render.Options{Cache: st.cache, NoSounds: true})
		if err != nil {
			return err
		}
		origin, rms, err := r.Levels(ctx, 0.01)
		if err != nil {
			return err
		}
		cuts = editor.SilenceCuts(editor.Levels{Origin: origin, Window: 0.01, RMS: rms}, o, &proj)
		return nil
	}, func(err error) {
		if err == nil && st.St.Version != version {
			err = errors.New("測っている間にタイムラインが変わったので抜かなかった")
		}
		if err != nil || len(cuts) == 0 {
			done(0, 0, err)
			return
		}
		total := 0.0
		for _, c := range cuts {
			total += c.End - c.Start
		}
		st.St.Extract(cuts)
		done(total, len(cuts), nil)
	})
}

// SaveForClose は閉じる前の保存。保存できたら true（保存先を決めずにやめたら false）。
func (st *Studio) SaveForClose() bool {
	st.save()
	return !st.St.Dirty
}
