// Package diff provides text comparison utilities for FileVault.
// Authors: dyelubay, bsandykb
package diff

import (
	"strings"
)

func CompareText(a, b string) []string {
	linesA := strings.Split(a, "\n")
	linesB := strings.Split(b, "\n")
	maxLen := len(linesA)
	if len(linesB) > maxLen {
		maxLen = len(linesB)
	}

	var diffLines []string
	for i := 0; i < maxLen; i++ {
		var lineA, lineB string
		if i < len(linesA) {
			lineA = linesA[i]
		}
		if i < len(linesB) {
			lineB = linesB[i]
		}
		if lineA == lineB {
			diffLines = append(diffLines, fmtLine(" ", i+1, lineA))
			continue
		}
		if lineA != "" {
			diffLines = append(diffLines, fmtLine("-", i+1, lineA))
		}
		if lineB != "" {
			diffLines = append(diffLines, fmtLine("+", i+1, lineB))
		}
	}
	return diffLines
}

func MergeText(base, local, remote string) (string, bool) {
	if local == remote {
		return local, true
	}
	if local == base {
		return remote, true
	}
	if remote == base {
		return local, true
	}

	baseLines := strings.Split(base, "\n")
	localLines := strings.Split(local, "\n")
	remoteLines := strings.Split(remote, "\n")

	maxLen := len(baseLines)
	if len(localLines) > maxLen {
		maxLen = len(localLines)
	}
	if len(remoteLines) > maxLen {
		maxLen = len(remoteLines)
	}

	merged := make([]string, 0, maxLen)
	conflict := false
	for i := 0; i < maxLen; i++ {
		var b, l, r string
		if i < len(baseLines) {
			b = baseLines[i]
		}
		if i < len(localLines) {
			l = localLines[i]
		}
		if i < len(remoteLines) {
			r = remoteLines[i]
		}

		switch {
		case l == r:
			merged = append(merged, l)
		case l == b:
			merged = append(merged, r)
		case r == b:
			merged = append(merged, l)
		default:
			conflict = true
			merged = append(merged, "<<<<<<< LOCAL")
			merged = append(merged, l)
			merged = append(merged, "=======")
			merged = append(merged, r)
			merged = append(merged, ">>>>>>> REMOTE")
		}
	}

	return strings.Join(merged, "\n"), !conflict
}

func fmtLine(prefix string, lineNum int, content string) string {
	return prefix + " " + strings.TrimRight(content, "\r")
}
