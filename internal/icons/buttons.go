package icons

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Button はアイコンと文字のボタン。
func Button(svg *ui.SVG, text string) ui.Element {
	return ui.Button("").Label(text).Children(func() { iconText(svg, text) })
}

// PrimaryButton はアイコンと文字の、目立つボタン。
func PrimaryButton(svg *ui.SVG, text string) ui.Element {
	return ui.PrimaryButton("").Label(text).Children(func() { iconText(svg, text) })
}

// IconButton はアイコンだけのボタン。label は読み上げとツールチップに使う。
func IconButton(svg *ui.SVG, label string) ui.Element {
	return ui.Button("").Label(label).Tooltip(label).Children(func() { ui.Icon(svg) })
}

// MenuButton はアイコンと文字と下向きの矢印の、メニューを開くボタン。
func MenuButton(svg *ui.SVG, text string, build func(m *ui.Menu)) ui.Element {
	return ui.Button("").Label(text).Children(func() {
		iconText(svg, text)
		ui.Icon(Chevron).Style(s.Width(12), s.Height(12), s.TextColor(s.Palette.TextMuted))
	}).Menu(build)
}

func iconText(svg *ui.SVG, text string) {
	ui.Icon(svg).Style(s.Width(15), s.Height(15))
	ui.Text(text).Style(s.NoWrap(true))
}
