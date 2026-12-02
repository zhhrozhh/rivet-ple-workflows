package pleworkflows

import (
	"context"
	"fmt"
	engine "github.com/zhhrozhh/rivet-engine"
	"strings"
	"testing"
)

func TestTaskLessonSelectionAndPersistence(t *testing.T) {
	dir := t.TempDir()
	tags := []string{"design", "geometry", "analysis", "quantity", "layout"}
	ctx := context.Background()
	response := `{"issue_tags":["spacing"],"pattern":"boundary error","check":"Check the edges"}`
	loop := &engine.ToolLoop{Model: func(_ context.Context, p string, tools []engine.Tool, _ []engine.Result) (engine.ModelStep, error) {
		if strings.HasPrefix(p, "Audit the candidate reusable lesson") {
			return engine.ModelStep{Text: `{"abstract":true}`}, nil
		}
		if len(tools) > 0 {
			return engine.ModelStep{}, fmt.Errorf("unexpected execution tools")
		}
		if strings.HasPrefix(p, "Classify") && (!strings.Contains(p, "spacing") || strings.Contains(p, "Check the edges")) {
			return engine.ModelStep{}, fmt.Errorf("invalid tag catalog")
		}
		return engine.ModelStep{Text: response}, nil
	}}
	for i := 0; i < 2; i++ {
		if err := writeReworkLesson(ctx, loop, dir, tags, "finding", "repair"); err != nil {
			t.Fatal(err)
		}
	}
	lessons, _, e := readTaskLessons(dir)
	if e != nil || len(lessons) != 1 {
		t.Fatalf("duplicate lesson: %v %v", lessons, e)
	}
	for _, tc := range []struct {
		read        string
		want, valid bool
	}{{"[]", false, true}, {`["spacing"]`, true, true}, {`["layout"]`, true, true}, {`["missing"]`, false, false}, {`["spacing","layout","analysis","geometry","design"]`, false, false}} {
		response = `{"task_tags":["one","two","three","four","five"],"read_tags":` + tc.read + "}"
		_, guidance, e := prepareTaskLessons(ctx, loop, dir, "test")
		if (e == nil) != tc.valid || strings.Contains(guidance, "Check the edges") != tc.want {
			t.Fatalf("selection %s: %s %v", tc.read, guidance, e)
		}
	}
}
