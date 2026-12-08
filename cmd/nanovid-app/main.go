// nanovid-app は動画の編集アプリ。
//
//	go run ./cmd/nanovid-app [プロジェクト.nanovid ...]
//
// 引数が無ければ新しいプロジェクトを開く。プロジェクトごとに 1 つのウィンドウ。
package main

import (
	"errors"
	"fmt"
	"image"
	"image/png"
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/hashrock/nanovid-go/editor"
	"github.com/hashrock/nanovid-go/internal/exportjob"
	"github.com/hashrock/nanovid-go/internal/macav"
	"github.com/hashrock/nanovid-go/model"
	"github.com/hashrock/nanovid-go/studio"
)

func main() {
	exportjob.Main() // 書き出し役として起こされたなら、書き出して終わる
	// .nanovid は Finder ではパッケージ（中身は project.json と素材）。開くのはどちらでもよい。
	mygo.App.SetOpenFileExtensions("nanovid", "json")
	opened := false
	mygo.App.OnOpenFile(func(path string) {
		opened = true
		openProject(path)
	})
	mygo.App.WhenReady(func() {
		// NANOVID_MCP=1 なら、AI から操作する MCP サーバを最初から入れておく。
		if os.Getenv("NANOVID_MCP") == "1" {
			if err := studio.SharedMCP().Start(); err != nil {
				log.Println(err)
			}
		}
		if !opened && !reopenLast() {
			newProject()
		}
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}

// host はファイルのパネルとウィンドウを開くこと。
type host struct{ win **mygo.Window }

func filters(exts []string) []mygo.FileFilter {
	if len(exts) == 0 {
		return nil
	}
	return []mygo.FileFilter{{Name: strings.Join(exts, ", "), Extensions: exts}}
}

func (h host) OpenFiles(title string, exts []string, multiple bool, done func([]string)) {
	if docs != nil {
		docs.openFiles(*h.win, exts, false, multiple, done)
		return
	}
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: *h.win, Title: title, Filters: filters(exts), Multiple: multiple})
	if err != nil {
		paths = nil
	}
	done(paths)
}

func (h host) SaveFile(title, name string, exts []string, done func(string)) {
	if docs != nil {
		docs.saveFile(*h.win, name, done)
		return
	}
	path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{Parent: *h.win, Title: title, DefaultPath: name, Filters: filters(exts), CreateDirectories: true})
	if err != nil {
		path = ""
	}
	done(path)
}

func (h host) ChooseFolder(title string, done func(string)) {
	if docs != nil {
		docs.openFiles(*h.win, nil, true, false, func(p []string) {
			if len(p) == 0 {
				done("")
				return
			}
			done(p[0])
		})
		return
	}
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: *h.win, Title: title, Directory: true, CreateDirectories: true})
	if err != nil || len(paths) == 0 {
		done("")
		return
	}
	done(paths[0])
}

func (h host) Bookmark(path string) []byte {
	if docs == nil {
		return nil
	}
	return docs.marks[path]
}

func (h host) Confirm(message, detail, ok string) bool {
	r, err := mygo.Dialog.Message(mygo.MessageOptions{
		Parent: *h.win, Message: message, Detail: detail,
		Buttons: []string{ok, "キャンセル"}, CancelButton: 1,
	})
	return err == nil && r.Button == 0
}

func (h host) OpenProject(path string) { openProject(path) }
func (h host) NewProject()             { newProject() }

func newProject() {
	p := model.Starter()
	p.Name = "無題"
	home, _ := os.UserHomeDir()
	show(editor.New(p, filepath.Join(home, "Movies"), ""))
}

func openProject(path string) {
	p, base, err := model.Load(path)
	if err != nil {
		mygo.Dialog.Error("開けません", err.Error())
		return
	}
	abs, _ := filepath.Abs(path)
	mygo.App.AddRecentDocument(abs)
	if docs != nil {
		docs.opened(abs, &p)
	}
	if p.Name == "" {
		p.Name = strings.TrimSuffix(filepath.Base(abs), filepath.Ext(abs))
	}
	show(editor.New(p, base, abs))
}

// show はプロジェクトのウィンドウを開く。未保存で閉じようとしたら確かめる。
func show(st *editor.Store) {
	var win *mygo.Window
	self, _ := os.Executable()
	o := studio.Options{Host: host{&win}, ExportCommand: []string{self}}
	// 録音と書き起こしは macOS の部品（internal/macav）。無い OS では ErrUnsupported で、操作を出さない。
	if rc, err := macav.NewRecorder(); err == nil {
		o.Recorder = rc
	} else if !errors.Is(err, errors.ErrUnsupported) {
		log.Println("録音:", err)
	}
	if tr, err := macav.NewTranscriber(); err == nil {
		o.Transcriber = tr
	} else if !errors.Is(err, errors.ErrUnsupported) {
		log.Println("書き起こし:", err)
	}
	// NANOVID_DEBUG_STILL にディレクトリを渡すと、止まっているときの絵を PNG で書く（確かめる用）。
	if dir := os.Getenv("NANOVID_DEBUG_STILL"); dir != "" {
		o.Preview.StillHook = func(frame int, img *image.RGBA) {
			f, err := os.Create(filepath.Join(dir, fmt.Sprintf("still-%05d.png", frame)))
			if err == nil {
				png.Encode(f, img)
				f.Close()
			}
		}
	}
	sv := studio.New(st, o)
	win = mygo.NewWindow(mygo.WindowOptions{
		Title:     st.Project.Name,
		Width:     1440,
		Height:    900,
		MinWidth:  960,
		MinHeight: 640,
		// 題は窓の中で描く（studio の titleBar）。信号機のボタンだけ残す。
		TitleBarStyle: mygo.TitleBarHiddenInset,
		Content: ui.View(func() {
			sv.View()
			ui.Watch(sv.Title, func(t, _ string) {
				win.SetTitle(t)
				win.SetDocumentEdited(st.Dirty)
			})
		}),
	})
	win.OnClose(func(e *mygo.CloseEvent) {
		if !st.Dirty {
			return
		}
		r, err := mygo.Dialog.Message(mygo.MessageOptions{
			Parent:             win,
			Type:               mygo.MessageWarning,
			Message:            fmt.Sprintf("「%s」の変更を保存しますか？", st.Project.Name),
			Detail:             "保存しないと、変更は失われます。",
			Buttons:            []string{"保存", "キャンセル", "保存しない"},
			CancelButton:       1,
			DestructiveButtons: []int{2},
		})
		if err != nil {
			e.PreventDefault()
			return
		}
		switch r.Button {
		case 0:
			if !sv.SaveForClose() {
				e.PreventDefault()
			}
		case 1:
			e.PreventDefault()
		}
	})
}
