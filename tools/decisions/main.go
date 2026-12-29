// Command decisions fails when a DECISION comment was removed or changed since a base commit, unless PR_BODY explains it.
package main

import (
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"
)

// A block comment's text may start on the line after its opening; a line comment's may not.
var marker = regexp.MustCompile(`(?m)(?:(//|#|--)[ \t]*|(/\*+|<!--)\s*(?:\*[ \t]*)?|^[ \t]*(\*)[ \t]+)DECISION(?: \([^)\n]*\))?:`)

var (
	htmlComment = regexp.MustCompile(`(?s)<!--.*?(?:-->|$)`)
	explanation = regexp.MustCompile(`(?m)^[ \t]*(?:[-*][ \t]+)?Decision removed:[ \t]*[^\s<].*?\.[ \t]+[^\s<]`)
)

func explained(body string) bool {
	return explanation.MatchString(htmlComment.ReplaceAllString(body, ""))
}

// decisions returns each marked comment as one line without its comment signs, so that moving, indenting or rewrapping
// one leaves it equal.
func decisions(src string) []string {
	var out []string
	for _, m := range marker.FindAllStringSubmatchIndex(src, -1) {
		text := src[m[0]:m[1]]
		text = text[strings.Index(text, "DECISION"):]
		if m[2] >= 0 {
			text += lineComment(src, m[0], m[1], src[m[2]:m[3]])
		} else {
			end := "*/"
			if m[4] >= 0 && src[m[4]:m[5]] == "<!--" {
				end = "-->"
			}
			rest, _, _ := strings.Cut(src[m[1]:], end)
			text += blockComment(rest)
		}
		out = append(out, strings.Join(strings.Fields(text), " "))
	}
	return out
}

func lineComment(src string, start, end int, sign string) string {
	first, rest, _ := strings.Cut(src[end:], "\n")
	before := src[strings.LastIndex(src[:start], "\n")+1 : start]
	if strings.TrimSpace(before) != "" {
		return first
	}
	for line := range strings.Lines(rest) {
		more, ok := strings.CutPrefix(strings.TrimSpace(line), sign)
		if !ok || strings.TrimSpace(more) == "" || marker.MatchString(line) {
			break
		}
		first += " " + more
	}
	return first
}

func blockComment(rest string) string {
	var out strings.Builder
	for i, line := range strings.Split(rest, "\n") {
		if i > 0 {
			if marker.MatchString(line) {
				break
			}
			line = strings.TrimPrefix(strings.TrimSpace(line), "*")
		}
		out.WriteString(line + " ")
	}
	return out.String()
}

func missing(before, after []string) []string {
	var gone []string
	after = slices.Clone(after)
	for _, d := range before {
		if i := slices.Index(after, d); i >= 0 {
			after = slices.Delete(after, i, i+1)
		} else {
			gone = append(gone, d)
		}
	}
	return gone
}

// Markdown describes the marker, and generated templ code repeats the comments of its source.
func skipped(path string) bool {
	return strings.HasSuffix(path, ".md") || strings.HasSuffix(path, "_templ.go")
}

func git(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("git %s: %w: %s", args[0], err, stderr.String())
	}
	return string(out), nil
}

func removedSince(dir, base string) ([]string, error) {
	from, err := git(dir, "merge-base", base, "HEAD")
	if err != nil {
		return nil, err
	}
	from = strings.TrimSpace(from)
	list, err := git(dir, "diff", "--name-status", "--no-renames", "-z", from, "HEAD")
	if err != nil {
		return nil, err
	}
	var before, after []string
	fields := strings.Split(strings.TrimSuffix(list, "\x00"), "\x00")
	for i := 0; i+1 < len(fields); i += 2 {
		status, path := fields[i], fields[i+1]
		if skipped(path) {
			continue
		}
		if status != "A" {
			src, err := git(dir, "cat-file", "-p", from+":"+path)
			if err != nil {
				return nil, err
			}
			before = append(before, decisions(src)...)
		}
		if status != "D" {
			src, err := git(dir, "cat-file", "-p", "HEAD:"+path)
			if err != nil {
				return nil, err
			}
			after = append(after, decisions(src)...)
		}
	}
	return missing(before, after), nil
}

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: decisions <base commit>")
		os.Exit(2)
	}
	gone, err := removedSince(".", os.Args[1])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	if len(gone) == 0 {
		fmt.Println("No DECISION comment was removed or changed.")
		return
	}
	fmt.Println("DECISION comments removed or changed:")
	for _, d := range gone {
		fmt.Println("  " + d)
	}
	if explained(os.Getenv("PR_BODY")) {
		fmt.Println("The pull request description explains this.")
		return
	}
	fmt.Println("\nPut them back, or add this line to the pull request description:\nDecision removed: <what>. <why>")
	os.Exit(1)
}
