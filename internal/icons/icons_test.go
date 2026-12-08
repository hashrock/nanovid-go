package icons

import "testing"

func TestLoaded(t *testing.T) {
	for _, s := range []any{Play, Pause, Trash, Captions} {
		if s == nil {
			t.Fatal("読めないアイコンがある")
		}
	}
}
