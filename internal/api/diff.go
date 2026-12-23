package api

import (
	"fmt"
	"strings"
)

// maxDiffCells limits the table of a diff, which is as large as the product of the changed parts of both texts. Beyond it the changed
// part is shown as removed and added as a whole.
const maxDiffCells = 4_000_000

// lines splits a text into its lines; an empty text has none.
func lines(text string) []string {
	if text == "" {
		return nil
	}
	return strings.Split(strings.TrimSuffix(text, "\n"), "\n")
}

// unified is a unified diff with one hunk that spans both texts.
func unified(a, b []string, nameA, nameB string) string {
	var out strings.Builder
	fmt.Fprintf(&out, "--- %s\n+++ %s\n", nameA, nameB)
	if len(a)+len(b) == 0 {
		return out.String()
	}
	fmt.Fprintf(&out, "@@ -1,%d +1,%d @@\n", len(a), len(b))
	write := func(mark string, some []string) {
		for _, line := range some {
			out.WriteString(mark + line + "\n")
		}
	}
	head := 0
	for head < min(len(a), len(b)) && a[head] == b[head] {
		head++
	}
	tail := 0
	for tail < min(len(a), len(b))-head && a[len(a)-1-tail] == b[len(b)-1-tail] {
		tail++
	}
	write(" ", a[:head])
	changes(a[head:len(a)-tail], b[head:len(b)-tail], write)
	write(" ", a[len(a)-tail:])
	return out.String()
}

// changes writes the difference between two texts along their longest common subsequence of lines.
func changes(a, b []string, write func(mark string, some []string)) {
	if len(a)*len(b) > maxDiffCells {
		write("-", a)
		write("+", b)
		return
	}
	common := make([][]int, len(a)+1)
	for i := range common {
		common[i] = make([]int, len(b)+1)
	}
	for i := len(a) - 1; i >= 0; i-- {
		for j := len(b) - 1; j >= 0; j-- {
			if a[i] == b[j] {
				common[i][j] = common[i+1][j+1] + 1
			} else {
				common[i][j] = max(common[i+1][j], common[i][j+1])
			}
		}
	}
	i, j := 0, 0
	for i < len(a) || j < len(b) {
		switch {
		case i < len(a) && j < len(b) && a[i] == b[j]:
			write(" ", a[i:i+1])
			i, j = i+1, j+1
		case j == len(b) || i < len(a) && common[i+1][j] >= common[i][j+1]:
			write("-", a[i:i+1])
			i++
		default:
			write("+", b[j:j+1])
			j++
		}
	}
}
