package model

import (
	"encoding/json"
	"fmt"
	"strconv"
)

// MARK: - props の値

// PropType は props の値の型。
type PropType string

const (
	PropString PropType = "string"
	PropNumber PropType = "number"
	PropColor  PropType = "color"
	PropPoint  PropType = "point"
	PropBool   PropType = "bool"
)

// PropValue は型つきの値。どれかひとつだけが入る。
//
// JSON は Swift の enum の形: {"string":{"_0":"…"}}、{"color":{"_0":{r,g,b,a}}} など。
type PropValue struct {
	Type   PropType
	String string
	Number float64
	Color  Color
	Point  Point
	Bool   bool
}

func StringValue(s string) PropValue  { return PropValue{Type: PropString, String: s} }
func NumberValue(v float64) PropValue { return PropValue{Type: PropNumber, Number: v} }
func ColorValue(c Color) PropValue    { return PropValue{Type: PropColor, Color: c} }
func PointValue(p Point) PropValue    { return PropValue{Type: PropPoint, Point: p} }
func BoolValue(b bool) PropValue      { return PropValue{Type: PropBool, Bool: b} }

// DisplayText は文字として出すときの形。テキストノードに数値を結んだときもこれを描く。
func (v PropValue) DisplayText() string {
	switch v.Type {
	case PropString:
		return v.String
	case PropNumber:
		return strconv.FormatFloat(v.Number, 'g', -1, 64)
	case PropColor:
		return v.Color.Hex()
	case PropPoint:
		return fmt.Sprintf("%g, %g", v.Point.X, v.Point.Y)
	case PropBool:
		return strconv.FormatBool(v.Bool)
	}
	return ""
}

func (v PropValue) MarshalJSON() ([]byte, error) {
	var inner any
	switch v.Type {
	case PropString:
		inner = v.String
	case PropNumber:
		inner = v.Number
	case PropColor:
		inner = v.Color
	case PropPoint:
		inner = v.Point
	case PropBool:
		inner = v.Bool
	default:
		return nil, fmt.Errorf("props の値の型が無い")
	}
	return json.Marshal(map[PropType]unlabeled[any]{v.Type: {inner}})
}

func (v *PropValue) UnmarshalJSON(b []byte) error {
	var raw map[PropType]unlabeled[json.RawMessage]
	if err := json.Unmarshal(b, &raw); err != nil {
		return err
	}
	if len(raw) != 1 {
		return fmt.Errorf("props の値はひとつの型だけを持つ: %s", b)
	}
	for t, inner := range raw {
		*v = PropValue{Type: t}
		var err error
		switch t {
		case PropString:
			err = json.Unmarshal(inner.V, &v.String)
		case PropNumber:
			err = json.Unmarshal(inner.V, &v.Number)
		case PropColor:
			err = json.Unmarshal(inner.V, &v.Color)
		case PropPoint:
			err = json.Unmarshal(inner.V, &v.Point)
		case PropBool:
			err = json.Unmarshal(inner.V, &v.Bool)
		default:
			err = fmt.Errorf("知らない型 %q", t)
		}
		if err != nil {
			return fmt.Errorf("props の値（%s）: %w", t, err)
		}
	}
	return nil
}

// PropDef はテンプレートが公開する、インスタンスで上書きできるプロパティ。
type PropDef struct {
	ID               string    `json:"id"`
	Key              string    `json:"key"`
	Label            string    `json:"label"`
	Type             PropType  `json:"type"`
	DefaultValue     PropValue `json:"defaultValue"`
	ShowInBulkEditor bool      `json:"showInBulkEditor"`
}

// ValueRef はノードのプロパティ。固定値か、props への結び付けのどちらか。
//
// JSON は {"literal":{"_0":<PropValue>}} か {"prop":{"_0":"key"}}。
type ValueRef struct {
	Literal *PropValue
	Prop    string
}

func Literal(v PropValue) ValueRef { return ValueRef{Literal: &v} }
func Bind(key string) ValueRef     { return ValueRef{Prop: key} }

// Resolve は props から値を引く。結んだ key が無ければ false。
func (r ValueRef) Resolve(props map[string]PropValue) (PropValue, bool) {
	if r.Literal != nil {
		return *r.Literal, true
	}
	v, ok := props[r.Prop]
	return v, ok
}

// ColorOr は色として引く。引けない・色でないときは fallback。
func (r ValueRef) ColorOr(props map[string]PropValue, fallback Color) Color {
	if v, ok := r.Resolve(props); ok && v.Type == PropColor {
		return v.Color
	}
	return fallback
}

func (r ValueRef) MarshalJSON() ([]byte, error) {
	if r.Literal != nil {
		return json.Marshal(map[string]unlabeled[PropValue]{"literal": {*r.Literal}})
	}
	return json.Marshal(map[string]unlabeled[string]{"prop": {r.Prop}})
}

func (r *ValueRef) UnmarshalJSON(b []byte) error {
	var raw struct {
		Literal *unlabeled[PropValue] `json:"literal"`
		Prop    *unlabeled[string]    `json:"prop"`
	}
	if err := json.Unmarshal(b, &raw); err != nil {
		return err
	}
	switch {
	case raw.Literal != nil:
		v := raw.Literal.V
		*r = ValueRef{Literal: &v}
	case raw.Prop != nil:
		*r = ValueRef{Prop: raw.Prop.V}
	default:
		return fmt.Errorf("値の参照は literal か prop: %s", b)
	}
	return nil
}

// MARK: - レイアウト

// Anchor は RelFrame のどこを (X, Y) に合わせるか。
type Anchor string

const (
	AnchorTopLeft     Anchor = "topLeft"
	AnchorTop         Anchor = "top"
	AnchorTopRight    Anchor = "topRight"
	AnchorLeft        Anchor = "left"
	AnchorCenter      Anchor = "center"
	AnchorRight       Anchor = "right"
	AnchorBottomLeft  Anchor = "bottomLeft"
	AnchorBottom      Anchor = "bottom"
	AnchorBottomRight Anchor = "bottomRight"
)

// Unit は 0…1 の単位矩形の中での基準点。y は上が 0。
func (a Anchor) Unit() Point {
	switch a {
	case AnchorTopLeft:
		return Point{0, 0}
	case AnchorTop:
		return Point{0.5, 0}
	case AnchorTopRight:
		return Point{1, 0}
	case AnchorLeft:
		return Point{0, 0.5}
	case AnchorRight:
		return Point{1, 0.5}
	case AnchorBottomLeft:
		return Point{0, 1}
	case AnchorBottom:
		return Point{0.5, 1}
	case AnchorBottomRight:
		return Point{1, 1}
	}
	return Point{0.5, 0.5}
}

// RelFrame はキャンバスに対する相対フレーム（0…1）。
type RelFrame struct {
	// X, Y はアンカーの位置。キャンバスの左上が (0,0)、右下が (1,1)。
	X float64 `json:"x"`
	Y float64 `json:"y"`
	// Width はキャンバス幅に対する割合。テキストはこの幅で折り返す。
	Width float64 `json:"width"`
	// Height はキャンバス高さに対する割合。テキストでは実測の高さを使う。
	Height float64 `json:"height"`
	Anchor Anchor  `json:"anchor"`
}

// Rect は実ピクセルの矩形。measuredHeight が正ならそれを高さに使う。
func (f RelFrame) Rect(canvas Size, measuredHeight float64) Rect {
	w := f.Width * canvas.W
	h := f.Height * canvas.H
	if measuredHeight > 0 {
		h = measuredHeight
	}
	u := f.Anchor.Unit()
	return Rect{f.X*canvas.W - w*u.X, f.Y*canvas.H - h*u.Y, w, h}
}

// MARK: - ノード

// TextAlign は行の揃え。
type TextAlign string

const (
	AlignLeft   TextAlign = "left"
	AlignCenter TextAlign = "center"
	AlignRight  TextAlign = "right"
)

// FontSpec は書体。大きさはキャンバス高さに対する割合で持つ。
type FontSpec struct {
	// Name は PostScript 名。空なら system の書体。
	Name         string  `json:"name"`
	RelativeSize float64 `json:"relativeSize"`
	// Weight は NSFont.Weight 相当（-1…1）。0 が regular、0.4 が bold。
	Weight float64 `json:"weight"`
}

// PointSize はキャンバスでの文字の大きさ（px）。
func (f FontSpec) PointSize(canvas Size) float64 { return f.RelativeSize * canvas.H }

// TextNodeSpec は文字のノード。
type TextNodeSpec struct {
	Text  ValueRef  `json:"text"`
	Color ValueRef  `json:"color"`
	Font  FontSpec  `json:"font"`
	Align TextAlign `json:"align"`
	// LineSpacing は行送りの追加分（文字の大きさ比）。
	LineSpacing float64 `json:"lineSpacing"`
	// StrokeWidth は縁取りの太さ（文字の大きさ比）。0 なら無し。
	StrokeWidth float64  `json:"strokeWidth"`
	StrokeColor ValueRef `json:"strokeColor"`
	// ShadowRadius は影のぼかし（キャンバス高さ比）。0 なら無し。
	ShadowRadius float64  `json:"shadowRadius"`
	ShadowColor  ValueRef `json:"shadowColor"`
	// ShadowOffset は影のずれ（キャンバス高さ比）。y は下が正。
	ShadowOffset Point `json:"shadowOffset"`
}

// RectNodeSpec は角丸の板。
type RectNodeSpec struct {
	Fill ValueRef `json:"fill"`
	// CornerRadius はキャンバス高さ比。
	CornerRadius float64 `json:"cornerRadius"`
	// FitToNodeID が指すテキストノードの、実際に文字が乗る範囲を囲む（字幕の背景板）。
	FitToNodeID *string `json:"fitToNodeID,omitempty"`
	// Padding は FitToNodeID のときの余白（キャンバス高さ比）。
	Padding Point `json:"padding"`
}

// NodeKind は文字か板のどちらか。
type NodeKind struct {
	Text *TextNodeSpec
	Rect *RectNodeSpec
}

func (k NodeKind) MarshalJSON() ([]byte, error) {
	switch {
	case k.Text != nil:
		return json.Marshal(map[string]unlabeled[*TextNodeSpec]{"text": {k.Text}})
	case k.Rect != nil:
		return json.Marshal(map[string]unlabeled[*RectNodeSpec]{"rect": {k.Rect}})
	}
	return nil, fmt.Errorf("ノードの種類が空")
}

func (k *NodeKind) UnmarshalJSON(b []byte) error {
	var raw struct {
		Text *unlabeled[*TextNodeSpec] `json:"text"`
		Rect *unlabeled[*RectNodeSpec] `json:"rect"`
	}
	if err := json.Unmarshal(b, &raw); err != nil {
		return err
	}
	*k = NodeKind{}
	if raw.Text != nil {
		k.Text = raw.Text.V
	}
	if raw.Rect != nil {
		k.Rect = raw.Rect.V
	}
	if (k.Text == nil) == (k.Rect == nil) {
		return fmt.Errorf("ノードは text か rect のどちらか一方: %s", b)
	}
	return nil
}

// TemplateNode はテンプレートの 1 層。
type TemplateNode struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Frame    RelFrame `json:"frame"`
	Opacity  float64  `json:"opacity"`
	IsHidden bool     `json:"isHidden"`
	Kind     NodeKind `json:"kind"`
}

func (n *TemplateNode) UnmarshalJSON(b []byte) error {
	type plain TemplateNode
	v := plain{Opacity: 1}
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	*n = TemplateNode(v)
	return nil
}

// MARK: - テンプレート

// TextTemplate は文字の見た目の型。インスタンスは props だけを持つ。
type TextTemplate struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Nodes は背面から前面の順。
	Nodes []TemplateNode `json:"nodes"`
	Props []PropDef      `json:"props"`
}

// DefaultProps は props の既定値。key が重なったら先勝ち。
func (t TextTemplate) DefaultProps() map[string]PropValue {
	m := make(map[string]PropValue, len(t.Props))
	for _, d := range t.Props {
		if _, ok := m[d.Key]; !ok {
			m[d.Key] = d.DefaultValue
		}
	}
	return m
}

// TextInstance はタイムラインに置くテキスト。テンプレートを参照し、
// 既定値から変えた props だけを持つ。
type TextInstance struct {
	TemplateID string               `json:"templateID"`
	Props      map[string]PropValue `json:"props"`
}

// ResolvedProps は既定値にインスタンスの上書きを重ねたもの。
func (i TextInstance) ResolvedProps(t TextTemplate) map[string]PropValue {
	m := t.DefaultProps()
	for k, v := range i.Props {
		m[k] = v
	}
	return m
}
