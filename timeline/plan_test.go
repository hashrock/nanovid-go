package timeline

import (
	"slices"
	"testing"

	"github.com/hashrock/nanovid-go/model"
)

func project() model.Project {
	p := model.Starter()
	p.Assets = []model.Asset{{ID: "V", Kind: model.AssetVideo, HasVideo: true, HasAudio: true, Duration: 10},
		{ID: "I", Kind: model.AssetImage}}
	media := func(id string, start, dur float64) model.Clip {
		return model.Clip{ID: id, Name: id, Start: start, Duration: dur, Opacity: 1, Volume: 1, Transform: model.Identity,
			Content: model.ClipContent{Media: &model.MediaRef{AssetID: id[:1], SourceStart: 1}}}
	}
	p.Tracks[0].Clips = []model.Clip{media("V1", 0, 2), media("I1", 2, 1)}
	p.Tracks[1].Clips = []model.Clip{{ID: "T1", Start: 1, Duration: 1.5, Opacity: 1, Transform: model.Identity,
		Content: model.ClipContent{Text: &model.TextInstance{TemplateID: p.TextTemplates[0].ID}}},
		{ID: "T2", Start: 2.5, Duration: 0.5, Opacity: 1, Content: model.ClipContent{Text: &model.TextInstance{TemplateID: "nope"}}}}
	return p
}

func TestPlan(t *testing.T) {
	pl := Build(project())
	if pl.Frames != 90 || pl.First != 0 {
		t.Fatalf("frames %d first %d", pl.Frames, pl.First)
	}
	if len(pl.Layers) != 3 || len(pl.Skipped) != 1 || pl.Skipped[0].ClipID != "T2" {
		t.Fatalf("layers %d skipped %+v", len(pl.Layers), pl.Skipped)
	}
	if len(pl.Sounds) != 1 || pl.Sounds[0].Clip.ID != "V1" {
		t.Fatalf("sounds %+v", pl.Sounds)
	}
	ids := func(i int) []string {
		var s []string
		for _, l := range pl.Visible(i) {
			s = append(s, l.Clip.ID)
		}
		return s
	}
	for _, tc := range []struct {
		frame int
		want  []string
	}{{0, []string{"V1"}}, {30, []string{"V1", "T1"}}, {59, []string{"V1", "T1"}}, {60, []string{"I1", "T1"}}, {75, []string{"I1"}}, {89, []string{"I1"}}} {
		if got := ids(tc.frame); !slices.Equal(got, tc.want) {
			t.Errorf("frame %d: %v, want %v", tc.frame, got, tc.want)
		}
	}
	if got := pl.Segments(); !slices.Equal(got, []int{0, 30, 60, 75}) {
		t.Errorf("segments %v", got)
	}
	if got := pl.SegmentMidpoints(); !slices.Equal(got, []int{14, 44, 67, 82}) {
		t.Errorf("midpoints %v", got)
	}
	if got := pl.SourceTime(pl.Layers[0], 15); got != 1.5 {
		t.Errorf("source time %v", got)
	}
}

func TestPlanOutputRange(t *testing.T) {
	p := project()
	p.OutputRange = &model.OutputRange{Start: 1, End: 2.5}
	pl := Build(p)
	if pl.First != 30 || pl.Frames != 45 {
		t.Fatalf("first %d frames %d", pl.First, pl.Frames)
	}
	// 頭を切った映像は、素材の 1+1 秒から始まる。
	v := pl.Visible(0)[0]
	if got := pl.SourceTime(v, 0); got != 2 {
		t.Errorf("source time %v", got)
	}
	if pl.OutputFrame(100) != 44 || pl.OutputFrame(0) != 0 || pl.OutputFrame(1.5) != 15 {
		t.Errorf("OutputFrame")
	}
}
