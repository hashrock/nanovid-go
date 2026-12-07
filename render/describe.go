package render

import (
	"github.com/hashrock/nanovid-go/model"
	"github.com/hashrock/nanovid-go/timeline"
)

// LayerInfo は 1 コマに描くレイヤーの説明。検査の report.json に出す。
type LayerInfo struct {
	ClipID string             `json:"clipID"`
	Name   string             `json:"name"`
	Kind   timeline.LayerKind `json:"kind"`
	Z      int                `json:"z"`
	Alpha  float64            `json:"alpha"`
	// Rect はキャンバス座標での置き場所（回転の前）。テキストは文字と板の範囲。
	Rect     model.Rect `json:"rect"`
	Rotation float64    `json:"rotation,omitempty"`
	// SourceTime は映像のとき、見せる素材の時刻（秒）。
	SourceTime *float64 `json:"sourceTime,omitempty"`
	// Skipped は描けないレイヤー（素材が読めないなど）。
	Skipped string `json:"skipped,omitempty"`
}

// Describe は出力の i コマ目に描くレイヤー。背面から前面の順。
func (r *Renderer) Describe(i int) []LayerInfo {
	canvas := r.Plan.Canvas.Size()
	var out []LayerInfo
	for _, l := range r.Plan.Visible(i) {
		info := LayerInfo{ClipID: l.Clip.ID, Name: l.Clip.Name, Kind: l.Kind, Z: l.Z,
			Alpha: r.Plan.Alpha(l, i), Rotation: l.Clip.Transform.Rotation}
		switch l.Kind {
		case timeline.KindVideo:
			if v, ok := r.videos[l.Asset.ID]; ok {
				info.Rect = model.MediaRect(model.Size{W: float64(v.w), H: float64(v.h)}, l.Clip.Transform, canvas)
				st := r.Plan.SourceTime(l, i)
				info.SourceTime = &st
			} else {
				info.Skipped = "映像が読めない"
			}
		case timeline.KindImage:
			if b, ok := r.images[l.Asset.ID]; ok {
				w, h := b.Size()
				info.Rect = model.MediaRect(model.Size{W: float64(w), H: float64(h)}, l.Clip.Transform, canvas)
			} else {
				info.Skipped = "画像が読めない"
			}
		case timeline.KindText:
			if t, ok := r.texts[l.Clip.ID]; ok {
				info.Rect = model.OverlayRect(t.Ink, l.Clip.Transform, canvas)
			} else {
				info.Skipped = "描くものが無い"
			}
		}
		out = append(out, info)
	}
	return out
}
