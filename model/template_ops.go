package model

import "maps"

// Clone は深い複製。取り消しの履歴に積むのに使う。
func (p Project) Clone() Project {
	q := p
	q.Assets = make([]Asset, len(p.Assets))
	for i, a := range p.Assets {
		q.Assets[i] = a.clone()
	}
	q.Tracks = make([]Track, len(p.Tracks))
	for i, t := range p.Tracks {
		q.Tracks[i] = t.Clone()
	}
	q.TextTemplates = make([]TextTemplate, len(p.TextTemplates))
	for i, t := range p.TextTemplates {
		q.TextTemplates[i] = t.Clone()
	}
	if p.OutputRange != nil {
		r := *p.OutputRange
		q.OutputRange = &r
	}
	return q
}

func (a Asset) clone() Asset {
	if a.NaturalSize != nil {
		s := *a.NaturalSize
		a.NaturalSize = &s
	}
	if a.Embedded != nil {
		e := *a.Embedded
		a.Embedded = &e
	}
	a.Bookmark = append([]byte(nil), a.Bookmark...)
	return a
}

// Clone はトラックの深い複製。
func (t Track) Clone() Track {
	t.Clips = append([]Clip{}, t.Clips...)
	for i := range t.Clips {
		t.Clips[i].Content = t.Clips[i].Content.Clone()
	}
	return t
}

// Clone は中身の深い複製。
func (c ClipContent) Clone() ClipContent {
	if c.Media != nil {
		m := *c.Media
		return ClipContent{Media: &m}
	}
	if c.Text != nil {
		t := *c.Text
		t.Props = maps.Clone(c.Text.Props)
		return ClipContent{Text: &t}
	}
	return c
}

// Clone はテンプレートの深い複製（ID はそのまま）。
func (t TextTemplate) Clone() TextTemplate {
	t.Nodes = append([]TemplateNode{}, t.Nodes...)
	for i := range t.Nodes {
		t.Nodes[i].Kind = t.Nodes[i].Kind.clone()
	}
	t.Props = append([]PropDef{}, t.Props...)
	return t
}

func (k NodeKind) clone() NodeKind {
	if k.Text != nil {
		s := *k.Text
		return NodeKind{Text: &s}
	}
	if k.Rect != nil {
		s := *k.Rect
		if s.FitToNodeID != nil {
			id := *s.FitToNodeID
			s.FitToNodeID = &id
		}
		return NodeKind{Rect: &s}
	}
	return k
}

// PropDef は key の定義。無ければ nil。
func (t TextTemplate) PropDef(key string) *PropDef {
	for i := range t.Props {
		if t.Props[i].Key == key {
			return &t.Props[i]
		}
	}
	return nil
}

// Value は props の値。上書きが無ければテンプレートの既定値。
func (i TextInstance) Value(key string, t TextTemplate) (PropValue, bool) {
	if v, ok := i.Props[key]; ok {
		return v, true
	}
	if d := t.PropDef(key); d != nil {
		return d.DefaultValue, true
	}
	return PropValue{}, false
}

// Duplicated はノード ID を振り直した複製。背景板の追従先も新しい ID へ付け替える
// （付け替えないと追従先が見つからず、背景板が文字量に追従しなくなる）。
func (t TextTemplate) Duplicated(name string) TextTemplate {
	c := t.Clone()
	c.ID = NewID()
	c.Name = name
	ids := map[string]string{}
	for _, n := range t.Nodes {
		ids[n.ID] = NewID()
	}
	for i := range c.Nodes {
		c.Nodes[i].ID = ids[t.Nodes[i].ID]
		if r := c.Nodes[i].Kind.Rect; r != nil && r.FitToNodeID != nil {
			if nid, ok := ids[*r.FitToNodeID]; ok {
				r.FitToNodeID = &nid
			}
		}
	}
	for i := range c.Props {
		c.Props[i].ID = NewID()
	}
	return c
}

// RenamedKeys は旧版から props の key がどう変わったか。PropDef の ID で突き合わせる。
// 値は新しい key。消えた prop は含まない。
func (t TextTemplate) RenamedKeys(old TextTemplate) map[string]string {
	m := map[string]string{}
	for _, d := range old.Props {
		for _, n := range t.Props {
			if n.ID == d.ID {
				m[d.Key] = n.Key
			}
		}
	}
	return m
}

// ReconcilingProps は旧版からの props の変更（key の変更・削除）をノードの参照へ反映する。
// key を変えた prop を指す参照は新しい key へ、消した prop を指す参照はその既定値の固定値に
// する（参照先が無いと文字が空になって消えるため）。
func (t TextTemplate) ReconcilingProps(old TextTemplate) TextTemplate {
	renamed := t.RenamedKeys(old)
	current := map[string]bool{}
	for _, d := range t.Props {
		current[d.Key] = true
	}
	fix := func(r ValueRef) ValueRef {
		if r.Literal != nil {
			return r
		}
		if k, ok := renamed[r.Prop]; ok {
			return Bind(k)
		}
		if current[r.Prop] {
			return r
		}
		if d := old.PropDef(r.Prop); d != nil {
			return Literal(d.DefaultValue)
		}
		return r
	}
	c := t.Clone()
	for i := range c.Nodes {
		if s := c.Nodes[i].Kind.Text; s != nil {
			s.Text, s.Color, s.StrokeColor, s.ShadowColor = fix(s.Text), fix(s.Color), fix(s.StrokeColor), fix(s.ShadowColor)
		}
		if s := c.Nodes[i].Kind.Rect; s != nil {
			s.Fill = fix(s.Fill)
		}
	}
	return c
}

// Migrating はテンプレートの props の変更に合わせて上書き値を付け替える。
// key を変えた prop の値は新しい key へ移し、消えた prop の値と型が合わなくなった値は捨てる。
func (i TextInstance) Migrating(old, new TextTemplate) TextInstance {
	renamed := new.RenamedKeys(old)
	out := TextInstance{TemplateID: i.TemplateID, Props: map[string]PropValue{}}
	for key, v := range i.Props {
		target := ""
		if k, ok := renamed[key]; ok {
			target = k
		} else if old.PropDef(key) == nil {
			target = key // 旧版に定義の無い値。新版で定義されたならそのまま使う
		}
		if target == "" {
			continue
		}
		if d := new.PropDef(target); d != nil && d.Type == v.Type {
			out.Props[target] = v
		}
	}
	return out
}
