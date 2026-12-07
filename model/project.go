package model

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
)

// MARK: - 素材

// AssetKind は素材の種類。
type AssetKind string

const (
	AssetVideo AssetKind = "video"
	AssetAudio AssetKind = "audio"
	AssetImage AssetKind = "image"
)

// Asset は元ファイルへの参照だけを持つ。変換もコピーもしない。
type Asset struct {
	ID string `json:"id"`
	// Path は書類（.nanovid）のあるフォルダからの相対パスか、絶対パス。
	Path        string    `json:"path"`
	DisplayName string    `json:"displayName"`
	Kind        AssetKind `json:"kind"`
	// 取り込んだときに読んだメタデータ。
	Duration    float64 `json:"duration"`
	NaturalSize *Size   `json:"naturalSize,omitempty"`
	HasAudio    bool    `json:"hasAudio"`
	HasVideo    bool    `json:"hasVideo"`
	// Bookmark は Swift 版が App Sandbox のために持つ security-scoped bookmark。
	// こちらでは使わないが、読み書きで落とさないよう持ち回す（base64）。
	Bookmark []byte `json:"bookmark,omitempty"`
	Embedded *bool  `json:"embedded,omitempty"`
}

// Resolve は素材の絶対パス。base は書類のあるディレクトリ。
func (a Asset) Resolve(base string) string {
	if filepath.IsAbs(a.Path) || base == "" {
		return filepath.Clean(a.Path)
	}
	return filepath.Join(base, a.Path)
}

// MARK: - クリップ

// ClipContent は素材の一部か、テキスト。どちらか一方だけが入る。
//
// JSON は Swift の enum の形: {"media":{"assetID":…,"sourceStart":…}} か
// {"text":{"_0":{…}}}。
type ClipContent struct {
	Media *MediaRef
	Text  *TextInstance
}

// MediaRef は素材の SourceStart から、クリップの長さぶんを使う。
type MediaRef struct {
	AssetID     string  `json:"assetID"`
	SourceStart float64 `json:"sourceStart"`
}

func (c ClipContent) MarshalJSON() ([]byte, error) {
	switch {
	case c.Media != nil:
		return json.Marshal(map[string]any{"media": c.Media})
	case c.Text != nil:
		return json.Marshal(map[string]any{"text": unlabeled[*TextInstance]{c.Text}})
	}
	return nil, fmt.Errorf("クリップの中身が空")
}

func (c *ClipContent) UnmarshalJSON(b []byte) error {
	var raw struct {
		Media *MediaRef                 `json:"media"`
		Text  *unlabeled[*TextInstance] `json:"text"`
	}
	if err := json.Unmarshal(b, &raw); err != nil {
		return err
	}
	*c = ClipContent{Media: raw.Media}
	if raw.Text != nil {
		c.Text = raw.Text.V
	}
	if (c.Media == nil) == (c.Text == nil) {
		return fmt.Errorf("クリップの中身は media か text のどちらか一方: %s", b)
	}
	return nil
}

// Clip はタイムラインに置いたひとつの区間。
type Clip struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Start はタイムライン上の開始（秒）。
	Start    float64     `json:"start"`
	Duration float64     `json:"duration"`
	Content  ClipContent `json:"content"`

	// 映像
	Transform Transform `json:"transform"`
	Opacity   float64   `json:"opacity"`
	// 音声
	Volume float64 `json:"volume"`

	Fade Fade `json:"fade"`
}

func (c *Clip) UnmarshalJSON(b []byte) error {
	type plain Clip
	v := plain{Transform: Identity, Opacity: 1, Volume: 1}
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	*c = Clip(v)
	return nil
}

// NewClipDefaults は新しく作るクリップに、JSON で省いたときと同じ既定値を入れる
// （不透明度・音量 1、変形なし）。すでに値があればそのまま。
func NewClipDefaults(c Clip) Clip {
	if c.Opacity == 0 {
		c.Opacity = 1
	}
	if c.Volume == 0 {
		c.Volume = 1
	}
	if c.Transform == (Transform{}) {
		c.Transform = Identity
	}
	return c
}

func (c Clip) End() float64 { return c.Start + c.Duration }

// Contains は t がクリップの [始まり, 終わり) に入るか。
func (c Clip) Contains(t float64) bool { return t >= c.Start && t < c.End() }

// EffectiveOpacity は時刻 t（タイムライン上）での不透明度。フェード込み。
func (c Clip) EffectiveOpacity(t float64) float64 {
	return c.Opacity * c.Fade.Factor(t-c.Start, c.Duration)
}

// EffectiveVolume は時刻 t（タイムライン上）での音量。フェード込み。
func (c Clip) EffectiveVolume(t float64) float64 {
	return c.Volume * c.Fade.Factor(t-c.Start, c.Duration)
}

// MARK: - トラック

// TrackKind はトラックの種類。映像トラックにはテキストも置ける。
type TrackKind string

const (
	TrackVideo TrackKind = "video"
	TrackAudio TrackKind = "audio"
)

// Track はクリップの列。Clips は Start の昇順。
type Track struct {
	ID       string    `json:"id"`
	Name     string    `json:"name"`
	Kind     TrackKind `json:"kind"`
	IsMuted  bool      `json:"isMuted"`
	IsHidden bool      `json:"isHidden"`
	IsLocked bool      `json:"isLocked"`
	Clips    []Clip    `json:"clips"`
}

// Duration はいちばん後ろのクリップの終わり。
func (t Track) Duration() float64 {
	end := 0.0
	for _, c := range t.Clips {
		end = max(end, c.End())
	}
	return end
}

// MARK: - プロジェクト

// OutputRange は書き出す範囲。
type OutputRange struct {
	Start float64 `json:"start"`
	End   float64 `json:"end"`
}

// Project は編集内容のすべて。
type Project struct {
	FormatVersion int     `json:"formatVersion"`
	Name          string  `json:"name"`
	Canvas        Canvas  `json:"canvas"`
	Assets        []Asset `json:"assets"`
	// Tracks の先頭が最背面。
	Tracks        []Track        `json:"tracks"`
	TextTemplates []TextTemplate `json:"textTemplates"`
	// OutputRange が nil のあいだは、書き出す範囲はクリップの終端に追従する。
	OutputRange *OutputRange `json:"outputRange"`
}

// ContentEnd はクリップが置かれている末尾。
func (p *Project) ContentEnd() float64 {
	end := 0.0
	for _, t := range p.Tracks {
		end = max(end, t.Duration())
	}
	return end
}

// OutputStart は書き出す範囲の開始。
func (p *Project) OutputStart() float64 {
	if p.OutputRange == nil {
		return 0
	}
	return max(0, p.OutputRange.Start)
}

// OutputEnd は書き出す範囲の終了。開始より前には来ない。
func (p *Project) OutputEnd() float64 {
	end := p.ContentEnd()
	if p.OutputRange != nil {
		end = p.OutputRange.End
	}
	return max(p.OutputStart(), end)
}

// Duration は書き出される動画の尺。
func (p *Project) Duration() float64 { return max(0, p.OutputEnd()-p.OutputStart()) }

// Asset は ID で素材を引く。
func (p *Project) Asset(id string) *Asset {
	for i := range p.Assets {
		if strings.EqualFold(p.Assets[i].ID, id) {
			return &p.Assets[i]
		}
	}
	return nil
}

// Template は ID でテンプレートを引く。
func (p *Project) Template(id string) *TextTemplate {
	for i := range p.TextTemplates {
		if strings.EqualFold(p.TextTemplates[i].ID, id) {
			return &p.TextTemplates[i]
		}
	}
	return nil
}

// CroppedToOutputRange は書き出す範囲の外を落としたプロジェクトを返す。時刻はそのまま。
//
// 端を落とすのはフェードが終わったあとでだけ。Fade はクリップの端からの長さしか
// 持たないので、フェードの最中で切ると、切った先から改めて 0 から立ち上がり、
// 同じ時刻の見え方が変わってしまう。切らずに残しても、余分に描くのはフェードの
// 長さぶんだけで済む。
func (p Project) CroppedToOutputRange() Project {
	from, to := p.OutputStart(), p.OutputEnd()
	tracks := make([]Track, len(p.Tracks))
	for ti, track := range p.Tracks {
		cropped := track
		cropped.Clips = nil
		for _, clip := range track.Clips {
			if min(clip.End(), to)-max(clip.Start, from) <= 1e-9 {
				continue
			}
			wantHead := max(0, from-clip.Start)
			headCut := 0.0
			if wantHead >= clip.Fade.In {
				headCut = wantHead
			}
			wantTail := max(0, clip.End()-to)
			tailCut := 0.0
			if wantTail >= clip.Fade.Out {
				tailCut = wantTail
			}
			cut := clip
			cut.Start = clip.Start + headCut
			cut.Duration = clip.Duration - headCut - tailCut
			if m := clip.Content.Media; m != nil {
				cut.Content = ClipContent{Media: &MediaRef{AssetID: m.AssetID, SourceStart: m.SourceStart + headCut}}
			}
			cut.Fade = Fade{In: max(0, clip.Fade.In-headCut), Out: max(0, clip.Fade.Out-tailCut)}
			cropped.Clips = append(cropped.Clips, cut)
		}
		tracks[ti] = cropped
	}
	p.Tracks = tracks
	return p
}

// MARK: - Swift の enum の形

// unlabeled は Swift の enum の、ラベルの無い関連値 {"_0": …}。
type unlabeled[T any] struct {
	V T `json:"_0"`
}
