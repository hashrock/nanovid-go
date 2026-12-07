package model

// MARK: - 映像の配置

// FitScale は素材をキャンバスに収める倍率（Transform.Scale が 1 のときの大きさ）。
func FitScale(size, canvas Size) float64 {
	if size.W <= 0 || size.H <= 0 {
		return 1
	}
	return min(canvas.W/size.W, canvas.H/size.H)
}

// MediaRect は映像・画像をキャンバスに置く矩形（回転の前）。
// 素材の中心を、キャンバス中心から Position だけずらした所に置く。
func MediaRect(natural Size, t Transform, canvas Size) Rect {
	scale := FitScale(natural, canvas) * t.Scale
	w, h := natural.W*scale, natural.H*scale
	cx := canvas.W/2 + t.Position.X*canvas.W
	cy := canvas.H/2 + t.Position.Y*canvas.H
	return Rect{cx - w/2, cy - h/2, w, h}
}

// MARK: - テキストの配置

// OverlayRect はテキストのように、テンプレートが置き場所を決めているものの配置（回転の前）。
// テンプレートの位置を土台に、キャンバスの中心まわりに拡大し、そのうえで位置をずらす。
func OverlayRect(content Rect, t Transform, canvas Size) Rect {
	cx, cy := canvas.W/2, canvas.H/2
	return Rect{
		X: cx + t.Position.X*canvas.W + t.Scale*(content.X-cx),
		Y: cy + t.Position.Y*canvas.H + t.Scale*(content.Y-cy),
		W: content.W * t.Scale,
		H: content.H * t.Scale,
	}
}
