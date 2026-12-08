// Package icons は画面で使う Lucide のアイコン（https://lucide.dev、ISC ライセンス。lucide/LICENSE）。
//
// 使うものだけを lucide-static から lucide/ に写して埋め込んでいる。足すときは
// lucide-static の icons/<名前>.svg を lucide/ に写し、下に 1 行足す。
package icons

import (
	"embed"

	"github.com/egoist/mygo/ui"
)

//go:embed lucide/*.svg
var files embed.FS

func load(name string) *ui.SVG {
	b, err := files.ReadFile("lucide/" + name + ".svg")
	if err != nil {
		panic(err)
	}
	return ui.MustParseSVG(b)
}

var (
	// ツールバー
	File      = load("file-video")
	Undo      = load("undo-2")
	Redo      = load("redo-2")
	Split     = load("scissors")
	Trash     = load("trash-2")
	RippleDel = load("between-horizontal-start")
	Pack      = load("fold-horizontal")
	Extract   = load("brackets")
	Silence   = load("audio-lines")
	AI        = load("bot")
	Mic       = load("mic")
	Stop      = load("square")
	Export    = load("download")
	Chevron   = load("chevron-down")

	// 再生
	SkipBack    = load("skip-back")
	StepBack    = load("step-back")
	StepForward = load("step-forward")
	SkipForward = load("skip-forward")
	Play        = load("play")
	Pause       = load("pause")

	// 素材の種類
	Video = load("film")
	Audio = load("music")
	Image = load("image")
	Text  = load("type")

	// タイムライン
	Plus     = load("plus")
	ZoomIn   = load("zoom-in")
	ZoomOut  = load("zoom-out")
	Fit      = load("unfold-horizontal")
	Sound    = load("volume-2")
	Muted    = load("volume-x")
	Shown    = load("eye")
	Hidden   = load("eye-off")
	Locked   = load("lock")
	Unlocked = load("lock-open")
	More     = load("ellipsis")
	Captions = load("captions")

	// そのほか
	Import   = load("file-plus")
	Append   = load("list-end")
	Copy     = load("copy")
	Reset    = load("rotate-ccw")
	Edit     = load("pencil")
	Here     = load("crosshair")
	FitRange = load("scan-line")
	Forward  = load("bring-to-front")
	Backward = load("send-to-back")
	Close    = load("x")

	// 窓の枠
	Library   = load("panel-left")
	Inspector = load("panel-right")
	Share     = load("share")
	Minus     = load("minus")
	Waveform  = load("audio-waveform")
)
