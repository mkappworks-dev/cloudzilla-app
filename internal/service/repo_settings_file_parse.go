package service

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"reflect"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

const (
	MaxSettingsFileBytes       = 1 << 20
	maxSettingsFileLabels      = 1000
	maxSettingsFileBranchRules = 200
	maxSettingsFileTagRules    = 200
	maxSettingsFileListLen     = 1000
	maxSettingsFileQuote       = 100
)

type SettingsFileError struct {
	Line int
	Text string
}

func (e *SettingsFileError) Error() string {
	if e.Line == 0 {
		return e.Text
	}
	return "Line " + strconv.Itoa(e.Line) + ": " + e.Text
}

type jsonKind int

const (
	jsonNull jsonKind = iota
	jsonBool
	jsonNumber
	jsonString
	jsonArray
	jsonObject
)

type jsonNode struct {
	line   int
	kind   jsonKind
	flag   bool
	text   string
	items  []*jsonNode
	keys   []string
	fields map[string]*jsonNode
}

func (n *jsonNode) has(key string) bool { return n.fields[key] != nil }

func (n *jsonNode) errf(format string, args ...any) error {
	return &SettingsFileError{Line: n.line, Text: fmt.Sprintf(format, args...)}
}

func (n *jsonNode) at(key string) *jsonNode {
	if f := n.fields[key]; f != nil {
		return f
	}
	return n
}

type settingsFileItem struct {
	node *jsonNode
	path string
	key  string
}

type settingsFileSection struct {
	node  *jsonNode
	items []settingsFileItem
}

type settingsFile struct {
	features     *jsonNode
	pullRequests *jsonNode
	labels       *settingsFileSection
	branchRules  *settingsFileSection
	tagRules     *settingsFileSection
	pushRules    *jsonNode
	environments *settingsFileSection

	contributions *jsonNode
}

func parseSettingsFile(data []byte) (*settingsFile, error) {
	if len(data) > MaxSettingsFileBytes {
		return nil, &SettingsFileError{Text: "The file is larger than 1 MB."}
	}
	data = bytes.TrimPrefix(data, []byte("\ufeff"))
	if len(bytes.TrimSpace(data)) == 0 {
		return nil, &SettingsFileError{Text: "The file is empty."}
	}
	if !utf8.Valid(data) {
		return nil, &SettingsFileError{Text: "The file is not UTF-8 text."}
	}
	root, err := readJSON(data)
	if err != nil {
		return nil, err
	}
	if root.kind != jsonObject {
		return nil, root.errf("the file must be a JSON object")
	}
	version := root.fields["version"]
	if version == nil {
		return nil, root.errf("version is required")
	}
	if version.kind != jsonNumber || version.text != strconv.Itoa(model.RepoSettingsFileVersion) {
		return nil, version.errf("version must be %d", model.RepoSettingsFileVersion)
	}

	var f settingsFile
	for _, key := range root.keys {
		node := root.fields[key]
		switch key {
		case "version":
		case "features":
			f.features = node
			err = node.into(new(model.FeatureSettings), key)
		case "pull_requests":
			f.pullRequests = node
			err = node.into(new(model.PullRequestSettings), key)
		case "labels":
			f.labels, err = parseSection(node, key, "name", "labels", maxSettingsFileLabels,
				func(l *model.LabelSettings) string { return l.Name })
		case "branch_rules":
			f.branchRules, err = parseSection(node, key, "pattern", "branch rules", maxSettingsFileBranchRules,
				func(r *model.BranchRuleSettings) string { return strings.TrimSpace(r.Pattern) })
		case "tag_rules":
			f.tagRules, err = parseSection(node, key, "pattern", "tag rules", maxSettingsFileTagRules,
				func(r *model.TagRuleSettings) string { return strings.TrimSpace(r.Pattern) })
		case "push_rules":
			f.pushRules = node
			err = node.into(new(model.PushRuleSettings), key)
		case "environments":
			f.environments, err = parseSection(node, key, "name", "environments", MaxCIEnvironments,
				func(e *model.EnvironmentSettings) string { return strings.ToLower(e.Name) })
		case "contributions":
			f.contributions = node
			err = node.into(new(model.ContributionFileSettings), key)
		default:
			err = node.errf("%s is not a setting this file can hold", quoteSetting(key))
		}
		if err != nil {
			return nil, err
		}
	}
	return &f, nil
}

func parseSection[T any](node *jsonNode, path, keyField, noun string, limit int, keyOf func(*T) string) (*settingsFileSection, error) {
	if node.kind != jsonArray {
		return nil, node.errf("%s must be a list", path)
	}
	if len(node.items) > limit {
		return nil, node.errf("%s has %d entries; a file can have %d %s", path, len(node.items), limit, noun)
	}
	s := &settingsFileSection{node: node}
	seen := make(map[string]bool, len(node.items))
	for i, n := range node.items {
		var v T
		it := settingsFileItem{node: n, path: fmt.Sprintf("%s[%d]", path, i)}
		if err := n.into(&v, it.path); err != nil {
			return nil, err
		}
		it.key = keyOf(&v)
		if strings.TrimSpace(it.key) == "" {
			return nil, n.errf("%s.%s is required", it.path, keyField)
		}
		if seen[it.key] {
			return nil, n.fields[keyField].errf("%s.%s: %s is in the file twice", it.path, keyField, quoteSetting(it.key))
		}
		seen[it.key] = true
		s.items = append(s.items, it)
	}
	return s, nil
}

func (n *jsonNode) into(dst any, path string) error {
	return n.decode(reflect.ValueOf(dst).Elem(), path)
}

func (n *jsonNode) decode(dst reflect.Value, path string) error {
	switch dst.Kind() {
	case reflect.Struct:
		if n.kind != jsonObject {
			return n.errf("%s must be an object", path)
		}
		for _, key := range n.keys {
			field, ok := settingsFieldNamed(dst, key)
			if !ok {
				return n.fields[key].errf("%s.%s is not a known field", path, clipSetting(key))
			}
			if err := n.fields[key].decode(field, path+"."+key); err != nil {
				return err
			}
		}
	case reflect.Bool:
		if n.kind != jsonBool {
			return n.errf("%s must be true or false", path)
		}
		dst.SetBool(n.flag)
	case reflect.Int, reflect.Int64:
		bits := 32
		if dst.Kind() == reflect.Int64 {
			bits = 64
		}
		v, err := strconv.ParseInt(n.text, 10, bits)
		if n.kind != jsonNumber || err != nil {
			return n.errf("%s must be a whole number", path)
		}
		dst.SetInt(v)
	case reflect.String:
		if n.kind != jsonString {
			return n.errf("%s must be text", path)
		}
		if strings.ContainsRune(n.text, 0) {
			return n.errf("%s has a character that can't be stored", path)
		}
		dst.SetString(n.text)
	case reflect.Slice:
		if n.kind != jsonArray {
			return n.errf("%s must be a list", path)
		}
		if len(n.items) > maxSettingsFileListLen {
			return n.errf("%s can have %d entries", path, maxSettingsFileListLen)
		}
		list := reflect.MakeSlice(dst.Type(), len(n.items), len(n.items))
		for i, item := range n.items {
			at := fmt.Sprintf("%s[%d]", path, i)
			if err := item.decode(list.Index(i), at); err != nil {
				return err
			}
			if item.kind == jsonString && strings.TrimSpace(item.text) == "" {
				return item.errf("%s must not be empty", at)
			}
		}
		dst.Set(list)
	default:
		return fmt.Errorf("settings file: %s has an unsupported type %s", path, dst.Type())
	}
	return nil
}

func settingsFieldNamed(v reflect.Value, name string) (reflect.Value, bool) {
	for i := range v.NumField() {
		if v.Type().Field(i).Tag.Get("json") == name {
			return v.Field(i), true
		}
	}
	return reflect.Value{}, false
}

func readJSON(data []byte) (*jsonNode, error) {
	var raw json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		var syntax *json.SyntaxError
		if !errors.As(err, &syntax) {
			return nil, &SettingsFileError{Text: "The file is not valid JSON."}
		}
		at := min(max(syntax.Offset, 0), int64(len(data)))
		return nil, &SettingsFileError{Line: 1 + bytes.Count(data[:at], []byte("\n")), Text: "the JSON is broken: " + syntax.Error()}
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	r := &jsonReader{dec: dec, data: data, line: 1}
	tok, err := r.next()
	if err != nil {
		return nil, err
	}
	return r.node(tok)
}

type jsonReader struct {
	dec  *json.Decoder
	data []byte
	off  int64
	line int
}

func (r *jsonReader) next() (json.Token, error) {
	tok, err := r.dec.Token()
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, &SettingsFileError{Line: r.line, Text: "the JSON is broken: " + err.Error()}
	}
	end := r.dec.InputOffset()
	r.line += bytes.Count(r.data[r.off:end], []byte("\n"))
	r.off = end
	return tok, nil
}

func (r *jsonReader) node(tok json.Token) (*jsonNode, error) {
	n := &jsonNode{line: r.line}
	switch v := tok.(type) {
	case bool:
		n.kind, n.flag = jsonBool, v
	case json.Number:
		n.kind, n.text = jsonNumber, v.String()
	case string:
		n.kind, n.text = jsonString, v
	case json.Delim:
		if v == '[' {
			n.kind = jsonArray
			for r.dec.More() {
				tok, err := r.next()
				if err != nil {
					return nil, err
				}
				item, err := r.node(tok)
				if err != nil {
					return nil, err
				}
				n.items = append(n.items, item)
			}
		} else {
			n.kind, n.fields = jsonObject, map[string]*jsonNode{}
			for r.dec.More() {
				tok, err := r.next()
				if err != nil {
					return nil, err
				}
				key, _ := tok.(string)
				if n.fields[key] != nil {
					return nil, &SettingsFileError{Line: r.line, Text: quoteSetting(key) + " is given twice in one object"}
				}
				if tok, err = r.next(); err != nil {
					return nil, err
				}
				child, err := r.node(tok)
				if err != nil {
					return nil, err
				}
				n.keys = append(n.keys, key)
				n.fields[key] = child
			}
		}
		if _, err := r.next(); err != nil {
			return nil, err
		}
	}
	return n, nil
}

func clipSetting(s string) string {
	if runes := []rune(s); len(runes) > maxSettingsFileQuote {
		return string(runes[:maxSettingsFileQuote]) + "…"
	}
	return s
}

func quoteSetting(s string) string { return strconv.Quote(clipSetting(s)) }
