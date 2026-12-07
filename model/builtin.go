package model

import (
	"crypto/rand"
	"fmt"
)

// NewID は Swift の UUID().uuidString と同じ形（大文字）の ID。
func NewID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%X-%X-%X-%X-%X", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}

func textNode(name string, frame RelFrame, spec TextNodeSpec) TemplateNode {
	return TemplateNode{ID: NewID(), Name: name, Frame: frame, Opacity: 1, Kind: NodeKind{Text: &spec}}
}

func rectNode(name string, frame RelFrame, spec RectNodeSpec) TemplateNode {
	return TemplateNode{ID: NewID(), Name: name, Frame: frame, Opacity: 1, Kind: NodeKind{Rect: &spec}}
}

func propDef(key, label string, v PropValue) PropDef {
	return PropDef{ID: NewID(), Key: key, Label: label, Type: v.Type, DefaultValue: v, ShowInBulkEditor: true}
}

// defaultTextSpec は Swift 版 TextNodeSpec の既定値。
func defaultTextSpec() TextNodeSpec {
	return TextNodeSpec{
		Text:         Literal(StringValue("ここにテキスト")),
		Color:        Literal(ColorValue(White)),
		Font:         FontSpec{RelativeSize: 0.06, Weight: 0.4},
		Align:        AlignCenter,
		LineSpacing:  0.1,
		StrokeColor:  Literal(ColorValue(Black)),
		ShadowColor:  Literal(ColorValue(Color{0, 0, 0, 0.6})),
		ShadowOffset: Point{0, 0.003},
	}
}

// SubtitleTemplate は字幕。背景板が文字の実測幅に追従する。
func SubtitleTemplate() TextTemplate {
	frame := RelFrame{X: 0.5, Y: 0.88, Width: 0.86, Height: 0.12, Anchor: AnchorBottom}
	spec := defaultTextSpec()
	spec.Text, spec.Color = Bind("text"), Bind("textColor")
	spec.Font = FontSpec{RelativeSize: 0.055, Weight: 0.4}
	spec.LineSpacing, spec.ShadowRadius = 0.15, 0.004
	text := textNode("本文", frame, spec)
	plate := rectNode("背景板", frame, RectNodeSpec{
		Fill: Bind("plateColor"), CornerRadius: 0.012, FitToNodeID: &text.ID, Padding: Point{0.022, 0.016},
	})
	return TextTemplate{
		ID: NewID(), Name: "字幕",
		Nodes: []TemplateNode{plate, text},
		Props: []PropDef{
			propDef("text", "テキスト", StringValue("ここに字幕")),
			propDef("textColor", "文字色", ColorValue(White)),
			propDef("plateColor", "背景色", ColorValue(Color{0, 0, 0, 0.66})),
		},
	}
}

// PlainSubtitleTemplate はシンプル字幕。背景板なし、縁取りで浮かせる。
func PlainSubtitleTemplate() TextTemplate {
	spec := defaultTextSpec()
	spec.Text, spec.Color, spec.StrokeColor = Bind("text"), Bind("textColor"), Bind("strokeColor")
	spec.Font = FontSpec{RelativeSize: 0.058, Weight: 0.56}
	spec.LineSpacing, spec.StrokeWidth = 0.14, 0.09
	spec.ShadowRadius, spec.ShadowColor, spec.ShadowOffset = 0.005, Literal(ColorValue(Color{0, 0, 0, 0.5})), Point{0, 0.002}
	return TextTemplate{
		ID: NewID(), Name: "シンプル字幕",
		Nodes: []TemplateNode{textNode("本文", RelFrame{X: 0.5, Y: 0.9, Width: 0.88, Height: 0.12, Anchor: AnchorBottom}, spec)},
		Props: []PropDef{
			propDef("text", "テキスト", StringValue("ここに字幕")),
			propDef("textColor", "文字色", ColorValue(White)),
			propDef("strokeColor", "縁の色", ColorValue(Black)),
		},
	}
}

// LowerLeftNoteTemplate は左下に小さく置く注釈。
func LowerLeftNoteTemplate() TextTemplate {
	frame := RelFrame{X: 0.05, Y: 0.92, Width: 0.55, Height: 0.08, Anchor: AnchorBottomLeft}
	spec := defaultTextSpec()
	spec.Text, spec.Color = Bind("text"), Bind("textColor")
	spec.Font = FontSpec{RelativeSize: 0.034, Weight: 0.45}
	spec.Align, spec.LineSpacing, spec.ShadowRadius = AlignLeft, 0.12, 0.003
	text := textNode("本文", frame, spec)
	plate := rectNode("背景板", frame, RectNodeSpec{
		Fill: Bind("plateColor"), CornerRadius: 0.008, FitToNodeID: &text.ID, Padding: Point{0.016, 0.012},
	})
	return TextTemplate{
		ID: NewID(), Name: "テロップ（左下）",
		Nodes: []TemplateNode{plate, text},
		Props: []PropDef{
			propDef("text", "テキスト", StringValue("補足メモ")),
			propDef("textColor", "文字色", ColorValue(White)),
			propDef("plateColor", "背景色", ColorValue(MustHex("#000000A6"))),
		},
	}
}

// TitleTemplate は大見出しとサブ、アクセントの帯。
func TitleTemplate() TextTemplate {
	bar := rectNode("アクセント", RelFrame{X: 0.12, Y: 0.5, Width: 0.006, Height: 0.2, Anchor: AnchorLeft},
		RectNodeSpec{Fill: Bind("accent"), CornerRadius: 0.003, Padding: Point{0.02, 0.01}})
	ts := defaultTextSpec()
	ts.Text, ts.Color = Bind("title"), Bind("titleColor")
	ts.Font = FontSpec{RelativeSize: 0.095, Weight: 0.62}
	ts.Align, ts.LineSpacing, ts.ShadowRadius = AlignLeft, 0.08, 0.004
	ss := defaultTextSpec()
	ss.Text, ss.Color = Bind("subtitle"), Bind("accent")
	ss.Font = FontSpec{RelativeSize: 0.042, Weight: 0.4}
	ss.Align, ss.LineSpacing, ss.ShadowRadius = AlignLeft, 0.1, 0.003
	return TextTemplate{
		ID: NewID(), Name: "タイトル",
		Nodes: []TemplateNode{
			bar,
			textNode("見出し", RelFrame{X: 0.145, Y: 0.455, Width: 0.72, Height: 0.14, Anchor: AnchorBottomLeft}, ts),
			textNode("サブ", RelFrame{X: 0.145, Y: 0.5, Width: 0.72, Height: 0.08, Anchor: AnchorTopLeft}, ss),
		},
		Props: []PropDef{
			propDef("title", "見出し", StringValue("タイトル")),
			propDef("subtitle", "サブ", StringValue("subtitle")),
			propDef("titleColor", "見出し色", ColorValue(White)),
			propDef("accent", "アクセント", ColorValue(MustHex("#4FC3F7"))),
		},
	}
}

// Starter は新しく作るプロジェクト。映像・テロップ・音声のトラックと、同梱テンプレート。
func Starter() Project {
	return Project{
		FormatVersion: 1,
		Name:          "無題",
		Canvas:        DefaultCanvas(),
		Assets:        []Asset{},
		Tracks: []Track{
			{ID: NewID(), Name: "映像 1", Kind: TrackVideo, Clips: []Clip{}},
			{ID: NewID(), Name: "テロップ", Kind: TrackVideo, Clips: []Clip{}},
			{ID: NewID(), Name: "音声 1", Kind: TrackAudio, Clips: []Clip{}},
		},
		TextTemplates: []TextTemplate{SubtitleTemplate(), PlainSubtitleTemplate(), LowerLeftNoteTemplate(), TitleTemplate()},
	}
}
