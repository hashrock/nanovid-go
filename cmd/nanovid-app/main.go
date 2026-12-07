// nanovid-app はプロジェクトを開いて再生するアプリ（いまはプレビューだけ）。
//
//	go run ./cmd/nanovid-app [プロジェクト.nanovid]
//
// 引数が無ければ「開く」パネルで選ぶ。
package main

import (
	"fmt"
	"log"
	"os"
	"path/filepath"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/hashrock/nanovid-go/model"
	"github.com/hashrock/nanovid-go/preview"
	"github.com/hashrock/nanovid-go/render"
)

func main() {
	start := ""
	if len(os.Args) > 1 {
		start = os.Args[1]
	}
	mygo.App.WhenReady(func() {
		mygo.NewWindow(mygo.WindowOptions{
			Title:     "nanovid",
			Width:     1280,
			Height:    820,
			MinWidth:  720,
			MinHeight: 480,
			Content:   ui.View(func() { app(start) }),
		})
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}

// app は開いているプロジェクトを持つ。開き直すと前の再生を閉じる。
func app(start string) {
	// 引数で渡されたものは、シグナルを作る前に開いて初めの値にする
	// （組み立ての最中にシグナルを書き換えない）。
	var first *preview.Preview
	firstErr := ""
	if start != "" {
		p, err := load(start)
		if err != nil {
			firstErr = err.Error()
		}
		first = p
	}
	current := ui.NewSignal(first)
	failure := ui.NewSignal(firstErr)
	open := func(path string) {
		p, err := load(path)
		if err != nil {
			failure.Set(err.Error())
			return
		}
		if old := current.Peek(); old != nil {
			old.Close()
		}
		failure.Set("")
		current.Set(p)
	}
	choose := func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Title:   "プロジェクトを開く",
			Filters: []mygo.FileFilter{{Name: "nanovid", Extensions: []string{"nanovid", "json"}}},
		})
		if err != nil {
			failure.Set(err.Error())
			return
		}
		if len(paths) > 0 {
			open(paths[0])
		}
	}
	ui.OnCleanup(func() {
		if p := current.Peek(); p != nil {
			p.Close()
		}
	})
	ui.Shortcut(ui.Cmd, ui.KeyO, choose)

	ui.Dynamic(func() {
		p := current.Get()
		if p == nil {
			ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(12)).Children(func() {
				ui.Text("nanovid").Style(s.FontSize(28), s.FontWeight(s.Bold))
				ui.PrimaryButton("プロジェクトを開く…").OnClick(choose)
				ui.Text(failure.Get).Style(s.TextColor(s.Palette.Danger))
			})
			return
		}
		p.View()
	})
}

func load(path string) (*preview.Preview, error) {
	proj, base, err := model.Load(path)
	if err != nil {
		return nil, err
	}
	r, err := render.New(proj, base)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", filepath.Base(path), err)
	}
	return preview.New(r, preview.Options{})
}
