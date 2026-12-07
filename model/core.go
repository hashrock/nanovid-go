// Package model は nanovid の編集内容（プロジェクト）を表す。
//
// 描画にも OS にも触らない。JSON は Swift 版（Codable）が書く project.json と
// 同じ形にしてあり、既存の .nanovid をそのまま読み書きできる。
package model

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// MARK: - 時間

// 時間はすべて秒（float64）で持つ。編集の時点でコマ境界へ寄せてあるので、
// コマ番号へ直すときは丸めるだけでよい。

// MergeRanges は重なる・接する範囲をひとつにまとめる。下端の昇順で渡すこと。
func MergeRanges(rs []Range) []Range {
	var out []Range
	for _, r := range rs {
		if n := len(out); n > 0 && r.Start <= out[n-1].End+1e-9 {
			out[n-1].End = max(out[n-1].End, r.End)
			continue
		}
		out = append(out, r)
	}
	return out
}

// Range は [Start, End] の秒の範囲。
type Range struct {
	Start, End float64
}

// MARK: - 点と大きさ

// Point は Swift の CGPoint。JSON では [x, y] になる。
type Point struct {
	X, Y float64
}

func (p Point) MarshalJSON() ([]byte, error) {
	return json.Marshal([2]float64{p.X, p.Y})
}

func (p *Point) UnmarshalJSON(b []byte) error {
	var a [2]float64
	if err := json.Unmarshal(b, &a); err != nil {
		return fmt.Errorf("点は [x, y] で書く: %w", err)
	}
	p.X, p.Y = a[0], a[1]
	return nil
}

// Size は Swift の CGSize。JSON では [幅, 高さ] になる。
type Size struct {
	W, H float64
}

func (s Size) MarshalJSON() ([]byte, error) {
	return json.Marshal([2]float64{s.W, s.H})
}

func (s *Size) UnmarshalJSON(b []byte) error {
	var a [2]float64
	if err := json.Unmarshal(b, &a); err != nil {
		return fmt.Errorf("大きさは [幅, 高さ] で書く: %w", err)
	}
	s.W, s.H = a[0], a[1]
	return nil
}

// Rect はキャンバス座標（左上原点、y は下が正）の矩形。
type Rect struct {
	X, Y, W, H float64
}

func (r Rect) MinX() float64 { return r.X }
func (r Rect) MinY() float64 { return r.Y }
func (r Rect) MaxX() float64 { return r.X + r.W }
func (r Rect) MaxY() float64 { return r.Y + r.H }
func (r Rect) MidX() float64 { return r.X + r.W/2 }
func (r Rect) MidY() float64 { return r.Y + r.H/2 }

// Inset は四辺を dx, dy ずつ内へ寄せる。負なら外へ広げる。
func (r Rect) Inset(dx, dy float64) Rect {
	return Rect{r.X + dx, r.Y + dy, r.W - 2*dx, r.H - 2*dy}
}

// Union は両方を囲む矩形。空（幅か高さが 0 以下）の側は無視する。
func (r Rect) Union(o Rect) Rect {
	if r.W <= 0 || r.H <= 0 {
		return o
	}
	if o.W <= 0 || o.H <= 0 {
		return r
	}
	x0, y0 := min(r.X, o.X), min(r.Y, o.Y)
	x1, y1 := max(r.MaxX(), o.MaxX()), max(r.MaxY(), o.MaxY())
	return Rect{x0, y0, x1 - x0, y1 - y0}
}

// MARK: - キャンバス

// Canvas は出力する絵の大きさとコマの速さ。
type Canvas struct {
	Width           int   `json:"width"`
	Height          int   `json:"height"`
	FPS             int   `json:"fps"`
	BackgroundColor Color `json:"backgroundColor"`
}

// DefaultCanvas は 1920×1080、30fps、黒。
func DefaultCanvas() Canvas {
	return Canvas{Width: 1920, Height: 1080, FPS: 30, BackgroundColor: Black}
}

func (c Canvas) Size() Size { return Size{float64(c.Width), float64(c.Height)} }

// FrameDuration は 1 コマの秒数。
func (c Canvas) FrameDuration() float64 { return 1 / float64(c.FPS) }

// Snap は時刻をコマ境界へ寄せる。
func (c Canvas) Snap(seconds float64) float64 {
	return math.Round(seconds*float64(c.FPS)) / float64(c.FPS)
}

// FrameIndex は時刻にいちばん近いコマ境界の番号。
func (c Canvas) FrameIndex(seconds float64) int {
	return int(math.Round(seconds * float64(c.FPS)))
}

// FrameTime はコマ番号の始まりの時刻。
func (c Canvas) FrameTime(index int) float64 {
	return float64(index) / float64(c.FPS)
}

// LastFrameStart は end で終わる映像の、最後のコマが始まる時刻。
// 映像は [始まり, 終わり) の半開区間なので、終わりちょうどのコマは無い。
func (c Canvas) LastFrameStart(end float64) float64 {
	if end <= 0 {
		return 0
	}
	fps := float64(c.FPS)
	return max(0, (math.Ceil(end*fps-1e-6)-1)/fps)
}

// MARK: - 色

// Color は sRGB の RGBA。各成分 0…1。
type Color struct {
	R float64 `json:"r"`
	G float64 `json:"g"`
	B float64 `json:"b"`
	A float64 `json:"a"`
}

var (
	Black = Color{0, 0, 0, 1}
	White = Color{1, 1, 1, 1}
	Clear = Color{0, 0, 0, 0}
)

// ParseHex は "#RRGGBB" と "#RRGGBBAA" を読む。
func ParseHex(hex string) (Color, error) {
	s := strings.TrimPrefix(strings.TrimSpace(hex), "#")
	v, err := strconv.ParseUint(s, 16, 64)
	if err != nil {
		return Color{}, fmt.Errorf("色 %q が読めない: %w", hex, err)
	}
	ch := func(shift uint) float64 { return float64((v>>shift)&0xFF) / 255 }
	switch len(s) {
	case 6:
		return Color{ch(16), ch(8), ch(0), 1}, nil
	case 8:
		return Color{ch(24), ch(16), ch(8), ch(0)}, nil
	}
	return Color{}, fmt.Errorf("色 %q は #RRGGBB か #RRGGBBAA で書く", hex)
}

// MustHex は ParseHex の失敗で止まる版。決め打ちの色にだけ使う。
func MustHex(hex string) Color {
	c, err := ParseHex(hex)
	if err != nil {
		panic(err)
	}
	return c
}

// Hex は "#RRGGBB"（不透明）か "#RRGGBBAA"。
func (c Color) Hex() string {
	b := func(v float64) int { return int(math.Round(max(0, min(1, v)) * 255)) }
	if b(c.A) == 255 {
		return fmt.Sprintf("#%02X%02X%02X", b(c.R), b(c.G), b(c.B))
	}
	return fmt.Sprintf("#%02X%02X%02X%02X", b(c.R), b(c.G), b(c.B), b(c.A))
}

// MARK: - 変形

// Transform はキャンバスに対する相対変形。Position はキャンバス中心を原点とした
// 正規化座標（x は幅の割合、y は高さの割合、下が正）なので、解像度を変えても
// レイアウトが保たれる。Rotation はラジアン。
//
// Rotation の向きは Swift 版に合わせる。Swift 版は Core Image（y が上向き）で
// 回すので、正の値は画面の上で反時計回りになる。
type Transform struct {
	Position Point   `json:"position"`
	Scale    float64 `json:"scale"`
	Rotation float64 `json:"rotation"`
}

// Identity は動かさない変形。
var Identity = Transform{Scale: 1}

func (t Transform) IsIdentity() bool {
	return t.Position == (Point{}) && t.Scale == 1 && t.Rotation == 0
}

// MARK: - フェード

// Fade はクリップの頭と終わりの、不透明度（音量）の立ち上がりと立ち下がり。
type Fade struct {
	In  float64 `json:"inDuration"`
	Out float64 `json:"outDuration"`
}

// Clamped はクリップの長さに収める。インとアウトの和が尺を超えたら比を保って縮める。
func (f Fade) Clamped(duration float64) Fade {
	limit := max(0, duration)
	fin := func(v float64) float64 {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return 0
		}
		return max(0, v)
	}
	i, o := fin(f.In), fin(f.Out)
	if i+o > limit {
		if limit <= 0 {
			return Fade{}
		}
		s := limit / (i + o)
		i, o = i*s, o*s
	}
	return Fade{i, o}
}

// Factor はクリップ内の相対時刻 t での係数（0…1）。
func (f Fade) Factor(t, clipDuration float64) float64 {
	v := 1.0
	if f.In > 0 && t < f.In {
		v *= max(0, min(1, t/f.In))
	}
	if f.Out > 0 {
		if rest := clipDuration - t; rest < f.Out {
			v *= max(0, min(1, rest/f.Out))
		}
	}
	return v
}

func (t *Transform) UnmarshalJSON(b []byte) error {
	type plain Transform
	v := plain(Identity)
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	*t = Transform(v)
	return nil
}
