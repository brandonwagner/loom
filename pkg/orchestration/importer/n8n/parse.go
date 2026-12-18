// Copyright 2026 Teradata
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//	http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package n8n

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"
)

var utf8BOM = []byte{0xEF, 0xBB, 0xBF}

// Parse reads the JSON export of one n8n workflow. It returns an *Error when
// it refuses the file.
func Parse(data []byte, lim Limits) (*Workflow, error) {
	lim = lim.withDefaults()
	if len(data) > lim.MaxBytes {
		return nil, refuse(CodeTooLarge, "the file is %d bytes; the limit is %d", len(data), lim.MaxBytes)
	}
	data = bytes.TrimPrefix(data, utf8BOM)

	var top json.RawMessage
	if err := json.Unmarshal(data, &top); err != nil {
		return nil, refuse(CodeNotWorkflow, "the file is not JSON: %v", err)
	}
	if depth := nesting(top); depth > lim.MaxDepth {
		return nil, refuse(CodeTooLarge, "the file nests objects and lists %d deep; the limit is %d", depth, lim.MaxDepth)
	}
	switch k := kindOf(top); k {
	case kindObject:
	case kindList:
		var list []json.RawMessage
		if err := json.Unmarshal(top, &list); err != nil {
			return nil, refuse(CodeNotWorkflow, "the file is not JSON: %v", err)
		}
		return nil, refuse(CodeNotWorkflow, "the file is a list of %d entries, not one workflow: give the reader one workflow of the list", len(list))
	default:
		return nil, refuse(CodeNotWorkflow, "the file is %s, not a workflow object", k)
	}

	p := &parser{lim: lim}
	w, err := p.workflow(top)
	if err != nil {
		return nil, err
	}
	if p.total > 0 {
		e := refuse(CodeMalformed, "the reader cannot take the workflow: it found %d problem(s)", p.total)
		e.Problems = p.problems
		e.Total = p.total
		return nil, e
	}
	return w, nil
}

// kind is the JSON type of a value, worded for a message.
type kind string

const (
	kindObject kind = "an object"
	kindList   kind = "a list"
	kindString kind = "a string"
	kindNumber kind = "a number"
	kindBool   kind = "a boolean"
	kindNull   kind = "null"
)

// kindOf reads the type of a valid JSON value from its first byte. No value
// at all (a key that is not there) reads as null.
func kindOf(raw json.RawMessage) kind {
	for _, c := range raw {
		switch c {
		case ' ', '\t', '\r', '\n':
			continue
		case '{':
			return kindObject
		case '[':
			return kindList
		case '"':
			return kindString
		case 't', 'f':
			return kindBool
		case 'n':
			return kindNull
		}
		return kindNumber
	}
	return kindNull
}

// absent reports whether a key is not there or is written as null.
func absent(raw json.RawMessage) bool {
	return kindOf(raw) == kindNull
}

// nesting returns the deepest nesting of objects and lists in valid JSON.
func nesting(data []byte) int {
	depth, deepest := 0, 0
	inString, escaped := false, false
	for _, c := range data {
		if inString {
			switch {
			case escaped:
				escaped = false
			case c == '\\':
				escaped = true
			case c == '"':
				inString = false
			}
			continue
		}
		switch c {
		case '"':
			inString = true
		case '{', '[':
			depth++
			if depth > deepest {
				deepest = depth
			}
		case '}', ']':
			depth--
		}
	}
	return deepest
}

// object is a JSON object with its keys in the order of the file.
type object struct {
	order []string
	vals  map[string]json.RawMessage
}

// parser collects the problems of one file.
type parser struct {
	lim      Limits
	problems []Problem
	total    int
}

func (p *parser) addf(path, node, format string, args ...any) {
	p.total++
	if len(p.problems) < MaxProblems {
		p.problems = append(p.problems, Problem{Path: path, Node: node, Message: fmt.Sprintf(format, args...)})
	}
}

func join(path, key string) string {
	if path == "" {
		return key
	}
	return path + "." + key
}

// object reads raw as an object and keeps the order of its keys. A value
// that is not an object, and a key written twice, are problems; of a key
// written twice the first value is kept.
func (p *parser) object(raw json.RawMessage, path, node string) (object, bool) {
	o := object{vals: map[string]json.RawMessage{}}
	if k := kindOf(raw); k != kindObject {
		p.addf(path, node, "must be an object, got %s", k)
		return o, false
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	if _, err := dec.Token(); err != nil {
		p.addf(path, node, "cannot be read: %v", err)
		return o, false
	}
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			p.addf(path, node, "cannot be read: %v", err)
			return o, false
		}
		key, isString := tok.(string)
		if !isString {
			p.addf(path, node, "cannot be read: a key is not a string")
			return o, false
		}
		var val json.RawMessage
		if err := dec.Decode(&val); err != nil {
			p.addf(join(path, key), node, "cannot be read: %v", err)
			return o, false
		}
		if _, twice := o.vals[key]; twice {
			p.addf(join(path, key), node, "the key is written twice")
			continue
		}
		o.order = append(o.order, key)
		o.vals[key] = val
	}
	return o, true
}

// list reads raw as a list. ok is false, with a problem, for any other
// value.
func (p *parser) list(raw json.RawMessage, path, node string) ([]json.RawMessage, bool) {
	if k := kindOf(raw); k != kindList {
		p.addf(path, node, "must be a list, got %s", k)
		return nil, false
	}
	var items []json.RawMessage
	if err := json.Unmarshal(raw, &items); err != nil {
		p.addf(path, node, "cannot be read: %v", err)
		return nil, false
	}
	return items, true
}

// str reads an optional string. ok is false when the key is absent, and
// false with a problem when the value is of another type.
func (p *parser) str(raw json.RawMessage, path, node string) (string, bool) {
	if absent(raw) {
		return "", false
	}
	if k := kindOf(raw); k != kindString {
		p.addf(path, node, "must be a string, got %s", k)
		return "", false
	}
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		p.addf(path, node, "cannot be read: %v", err)
		return "", false
	}
	return s, true
}

// required reads a string that must be there and must not be empty.
func (p *parser) required(raw json.RawMessage, path, node, why string) (string, bool) {
	if absent(raw) {
		p.addf(path, node, "is missing: %s", why)
		return "", false
	}
	s, ok := p.str(raw, path, node)
	if !ok {
		return "", false
	}
	if strings.TrimSpace(s) == "" {
		p.addf(path, node, "is empty: %s", why)
		return "", false
	}
	return s, true
}

func (p *parser) boolean(raw json.RawMessage, path, node string) bool {
	if absent(raw) {
		return false
	}
	if k := kindOf(raw); k != kindBool {
		p.addf(path, node, "must be true or false, got %s", k)
		return false
	}
	var b bool
	if err := json.Unmarshal(raw, &b); err != nil {
		p.addf(path, node, "cannot be read: %v", err)
		return false
	}
	return b
}

// number reads an optional number. ok is false when the key is absent, and
// false with a problem when the value is of another type or is beyond what a
// float64 holds.
func (p *parser) number(raw json.RawMessage, path, node string) (float64, bool) {
	if absent(raw) {
		return 0, false
	}
	if k := kindOf(raw); k != kindNumber {
		p.addf(path, node, "must be a number, got %s", k)
		return 0, false
	}
	var f float64
	if err := json.Unmarshal(raw, &f); err != nil {
		p.addf(path, node, "is a number the reader does not hold: %s", strings.TrimSpace(string(raw)))
		return 0, false
	}
	return f, true
}

// index reads a number of an output or an input: a whole number from 0 that
// must be there.
func (p *parser) index(raw json.RawMessage, path, node string) (int, bool) {
	if absent(raw) {
		p.addf(path, node, "is missing: a connection names the number of the input it goes to")
		return 0, false
	}
	f, ok := p.number(raw, path, node)
	if !ok {
		return 0, false
	}
	if f != math.Trunc(f) || f < 0 || f > math.MaxInt32 {
		p.addf(path, node, "must be a whole number from 0, got %s", strings.TrimSpace(string(raw)))
		return 0, false
	}
	return int(f), true
}

// id reads an id, which an export writes as a string or as a number.
func (p *parser) id(raw json.RawMessage, path, node string) string {
	switch k := kindOf(raw); k {
	case kindNull:
		return ""
	case kindNumber:
		return strings.TrimSpace(string(raw))
	case kindString:
		s, _ := p.str(raw, path, node)
		return s
	default:
		p.addf(path, node, "must be a string or a number, got %s", k)
		return ""
	}
}

// workflow reads the top object. It returns an error for a refusal that is
// about the file as a whole; the problems of the content are collected on p.
func (p *parser) workflow(top json.RawMessage) (*Workflow, error) {
	o, ok := p.object(top, "", "")
	if !ok {
		return nil, refuse(CodeNotWorkflow, "the file cannot be read as an object")
	}
	nodes := o.vals["nodes"]
	if absent(nodes) {
		return nil, refuse(CodeNotWorkflow, `the file has no "nodes" list: it is not the export of an n8n workflow`)
	}
	if k := kindOf(nodes); k != kindList {
		return nil, refuse(CodeNotWorkflow, `"nodes" is %s, not a list: the file is not the export of an n8n workflow`, k)
	}

	w := &Workflow{byName: map[string]*Node{}}
	w.ID = p.id(o.vals["id"], "id", "")
	w.Name, _ = p.str(o.vals["name"], "name", "")
	w.Active = p.boolean(o.vals["active"], "active", "")
	if settings := o.vals["settings"]; !absent(settings) {
		if s, isObject := p.object(settings, "settings", ""); isObject {
			w.ExecutionOrder, _ = p.str(s.vals["executionOrder"], "settings.executionOrder", "")
		}
	}

	if err := p.nodes(w, nodes); err != nil {
		return nil, err
	}
	if err := p.connections(w, o.vals["connections"]); err != nil {
		return nil, err
	}
	return w, nil
}

func (p *parser) nodes(w *Workflow, raw json.RawMessage) error {
	items, ok := p.list(raw, "nodes", "")
	if !ok {
		return nil
	}
	if len(items) > p.lim.MaxNodes {
		return refuse(CodeTooLarge, "the workflow has %d nodes; the limit is %d", len(items), p.lim.MaxNodes)
	}
	first := map[string]int{}
	for i, item := range items {
		path := fmt.Sprintf("nodes[%d]", i)
		n, ok := p.node(item, path)
		if !ok {
			continue
		}
		w.Nodes = append(w.Nodes, n)
		if n.Name == "" {
			continue
		}
		if j, taken := first[n.Name]; taken {
			p.addf(path+".name", n.Name, "the name %q is also the name of nodes[%d]: connections name a node by its name", n.Name, j)
			continue
		}
		first[n.Name] = i
		w.byName[n.Name] = n
	}
	return nil
}

func (p *parser) node(raw json.RawMessage, path string) (*Node, bool) {
	o, ok := p.object(raw, path, "")
	if !ok {
		return nil, false
	}
	n := &Node{}
	n.Name, _ = p.required(o.vals["name"], path+".name", "", "connections name a node by its name")
	name := n.Name
	n.Type, _ = p.required(o.vals["type"], path+".type", name, "the type says what the node does")
	n.ID = p.id(o.vals["id"], path+".id", name)
	n.TypeVersion, _ = p.number(o.vals["typeVersion"], path+".typeVersion", name)
	n.Disabled = p.boolean(o.vals["disabled"], path+".disabled", name)
	n.Notes, _ = p.str(o.vals["notes"], path+".notes", name)
	n.Position, n.HasPosition = p.position(o.vals["position"], path+".position", name)

	if params := o.vals["parameters"]; !absent(params) {
		if k := kindOf(params); k != kindObject {
			p.addf(path+".parameters", name, "must be an object, got %s", k)
		} else {
			n.Parameters = params
		}
	}

	n.OnError = OnErrorStop
	continueOnFail := p.boolean(o.vals["continueOnFail"], path+".continueOnFail", name)
	if s, has := p.str(o.vals["onError"], path+".onError", name); has {
		switch OnError(s) {
		case OnErrorStop, OnErrorContinueRegular, OnErrorContinueError:
			n.OnError = OnError(s)
		default:
			p.addf(path+".onError", name, "must be %q, %q or %q, got %q", string(OnErrorStop), string(OnErrorContinueRegular), string(OnErrorContinueError), s)
		}
	} else if continueOnFail {
		n.OnError = OnErrorContinueRegular
	}

	if creds := o.vals["credentials"]; !absent(creds) {
		if c, isObject := p.object(creds, path+".credentials", name); isObject {
			n.CredentialTypes = append([]string(nil), c.order...)
			sort.Strings(n.CredentialTypes)
		}
	}
	return n, true
}

func (p *parser) position(raw json.RawMessage, path, node string) ([2]float64, bool) {
	var pos [2]float64
	if absent(raw) {
		return pos, false
	}
	const want = "must be a list of two numbers"
	if k := kindOf(raw); k != kindList {
		p.addf(path, node, "%s, got %s", want, k)
		return pos, false
	}
	var items []json.RawMessage
	if err := json.Unmarshal(raw, &items); err != nil || len(items) != 2 {
		p.addf(path, node, "%s, got a list of %d", want, len(items))
		return pos, false
	}
	for i, item := range items {
		if kindOf(item) != kindNumber {
			p.addf(path, node, "%s, got %s in it", want, kindOf(item))
			return [2]float64{}, false
		}
		if err := json.Unmarshal(item, &pos[i]); err != nil {
			p.addf(path, node, "%s the reader holds, got %s", want, strings.TrimSpace(string(item)))
			return [2]float64{}, false
		}
	}
	return pos, true
}

// connections reads the connections object: source name → kind → a list
// with one entry for each output, each a list of targets or null.
func (p *parser) connections(w *Workflow, raw json.RawMessage) error {
	if absent(raw) {
		return nil
	}
	sources, ok := p.object(raw, "connections", "")
	if !ok {
		return nil
	}
	read := 0
	for _, from := range sources.order {
		spath := fmt.Sprintf("connections[%q]", from)
		known := w.byName[from] != nil
		if !known {
			p.addf(spath, "", "no node of the file has the name %q", from)
		}
		kinds, ok := p.object(sources.vals[from], spath, from)
		if !ok {
			continue
		}
		for _, k := range kinds.order {
			if strings.TrimSpace(k) == "" {
				p.addf(fmt.Sprintf("%s[%q]", spath, k), from, "the kind of an output is empty: n8n writes %q or one of the AI kinds", KindMain)
				continue
			}
			kpath := spath + "." + k
			outputs, ok := p.list(kinds.vals[k], kpath, from)
			if !ok {
				continue
			}
			for out, targetsRaw := range outputs {
				if absent(targetsRaw) {
					continue
				}
				opath := fmt.Sprintf("%s[%d]", kpath, out)
				targets, ok := p.list(targetsRaw, opath, from)
				if !ok {
					continue
				}
				read += len(targets)
				if read > p.lim.MaxConnections {
					return refuse(CodeTooLarge, "the workflow has more than %d connections, which is the limit", p.lim.MaxConnections)
				}
				for i, t := range targets {
					c, ok := p.target(w, t, fmt.Sprintf("%s[%d]", opath, i), from)
					if !ok || !known {
						continue
					}
					c.From, c.Kind, c.Output = from, k, out
					w.Connections = append(w.Connections, c)
				}
			}
		}
	}
	return nil
}

func (p *parser) target(w *Workflow, raw json.RawMessage, path, from string) (Connection, bool) {
	var c Connection
	o, ok := p.object(raw, path, from)
	if !ok {
		return c, false
	}
	to, okTo := p.required(o.vals["node"], path+".node", from, "a connection names the node it goes to")
	if okTo && w.byName[to] == nil {
		p.addf(path+".node", from, "no node of the file has the name %q", to)
		okTo = false
	}
	toKind, okKind := p.required(o.vals["type"], path+".type", from, "a connection names the kind of the input it goes to")
	input, okInput := p.index(o.vals["index"], path+".index", from)
	if !okTo || !okKind || !okInput {
		return c, false
	}
	c.To, c.ToKind, c.Input = to, toKind, input
	return c, true
}
