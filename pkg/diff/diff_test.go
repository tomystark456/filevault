// Authors: dyelubay, bsandykb
package diff_test

import (
	"strings"
	"testing"

	"github.com/dyelubay/filevault/pkg/diff"
)

func TestCompareText(t *testing.T) {
	lines := diff.CompareText("a\nb", "a\nc")
	if len(lines) == 0 {
		t.Fatal("expected diff lines")
	}
}

func TestMergeTextNoConflict(t *testing.T) {
	base := "line1\nline2"
	local := "line1\nline2\nline3"
	remote := "line1\nline2"

	merged, ok := diff.MergeText(base, local, remote)
	if !ok {
		t.Fatal("expected merge possible")
	}
	if !strings.Contains(merged, "line3") {
		t.Fatalf("unexpected merge result: %s", merged)
	}
}

func TestMergeTextConflict(t *testing.T) {
	base := "same"
	local := "local-change"
	remote := "remote-change"

	_, ok := diff.MergeText(base, local, remote)
	if ok {
		t.Fatal("expected merge conflict")
	}
}
