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
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// FuzzParse holds Parse to what it promises for any input: it does not
// panic, it refuses with an *Error and no workflow, and a workflow it hands
// on is within the limits, has one node for each name, and has no connection
// to or from a name that no node has.
func FuzzParse(f *testing.F) {
	if data, err := os.ReadFile(filepath.Join("testdata", "triage.json")); err == nil {
		f.Add(data)
	}
	for _, seed := range []string{
		``,
		`null`,
		`[]`,
		`{"nodes": []}`,
		`{"nodes": [{"name": "A", "type": "t"}], "connections": {"A": {"main": [null, [{"node": "A", "type": "main", "index": 0}]]}}}`,
		`{"nodes": [{"name": "A", "type": "t", "name": "B"}]}`,
		`{"nodes": [{"name": "A", "type": "t", "position": [1e999, 0]}]}`,
		"\xEF\xBB\xBF" + `{"nodes": [{"name": "\u0000", "type": "t"}]}`,
	} {
		f.Add([]byte(seed))
	}

	lim := Limits{MaxBytes: 1 << 16, MaxDepth: 16, MaxNodes: 32, MaxConnections: 64}
	f.Fuzz(func(t *testing.T, data []byte) {
		w, err := Parse(data, lim)
		if err != nil {
			var e *Error
			if !errors.As(err, &e) {
				t.Fatalf("the error is %T, not *Error: %v", err, err)
			}
			if w != nil {
				t.Fatalf("a refusal came with a workflow")
			}
			if len(e.Problems) > MaxProblems || e.Total < len(e.Problems) {
				t.Fatalf("%d problems listed, %d in all", len(e.Problems), e.Total)
			}
			if e.Code == CodeMalformed && e.Total == 0 {
				t.Fatalf("a malformed file with no problem: %v", e)
			}
			_ = e.Error()
			return
		}
		if w == nil {
			t.Fatalf("no error and no workflow")
		}
		if len(w.Nodes) > lim.MaxNodes || len(w.Connections) > lim.MaxConnections {
			t.Fatalf("%d nodes and %d connections are beyond the limits", len(w.Nodes), len(w.Connections))
		}
		seen := map[string]bool{}
		for _, n := range w.Nodes {
			if n.Name == "" || n.Type == "" {
				t.Fatalf("a node with no name or no type: %+v", n)
			}
			if seen[n.Name] {
				t.Fatalf("two nodes have the name %q", n.Name)
			}
			seen[n.Name] = true
			if w.Node(n.Name) != n {
				t.Fatalf("Node(%q) is not the node of that name", n.Name)
			}
		}
		for _, c := range w.Connections {
			if !seen[c.From] || !seen[c.To] {
				t.Fatalf("a connection names a node the workflow does not have: %+v", c)
			}
			if c.Output < 0 || c.Input < 0 || c.Kind == "" || c.ToKind == "" {
				t.Fatalf("a connection with a bad end: %+v", c)
			}
		}
		checkOutline(t, w)
	})
}

// checkOutline holds Classify to what it promises for a workflow from Parse:
// one step for each node, outputs and inputs in order with no number twice,
// every end at a step the outline has, and each connection placed once.
func checkOutline(t *testing.T, w *Workflow) {
	o := Classify(w)
	if len(o.Steps) != len(w.Nodes) {
		t.Fatalf("%d steps for %d nodes", len(o.Steps), len(w.Nodes))
	}
	wired, parts := 0, 0
	for i, s := range o.Steps {
		if s.Node != w.Nodes[i] || o.Step(s.Node.Name) != s || s.Role == "" {
			t.Fatalf("step %d is not the step of node %d: %+v", i, i, s)
		}
		for j, out := range s.Outputs {
			if out.Index < 0 || j > 0 && s.Outputs[j-1].Index >= out.Index {
				t.Fatalf("the outputs of %q are out of order: %+v", s.Node.Name, s.Outputs)
			}
			for _, e := range out.To {
				if o.Step(e.Node) == nil {
					t.Fatalf("an output of %q goes to no step: %+v", s.Node.Name, e)
				}
			}
			wired += len(out.To)
		}
		from := 0
		for j, in := range s.Inputs {
			if in.Index < 0 || len(in.From) == 0 || j > 0 && s.Inputs[j-1].Index >= in.Index {
				t.Fatalf("the inputs of %q are out of order: %+v", s.Node.Name, s.Inputs)
			}
			from += len(in.From)
		}
		wired -= from
		for _, p := range s.Parts {
			if part := o.Step(p.Node); part == nil || p.Kind == KindMain {
				t.Fatalf("a part of %q is no part: %+v", s.Node.Name, p)
			}
		}
		parts += len(s.Parts)
		if s.Role == RoleNote && s.Reached {
			t.Fatalf("the flow got to the note %q", s.Node.Name)
		}
	}
	if wired != 0 {
		t.Fatalf("outputs and inputs differ by %d ends", wired)
	}
	main := 0
	for _, c := range w.Connections {
		if c.Kind == KindMain {
			main++
		}
	}
	if parts != len(w.Connections)-main {
		t.Fatalf("%d parts for %d connections that are not main", parts, len(w.Connections)-main)
	}
	for _, e := range o.Entries {
		if e.Role != RoleTrigger || e.Node.Disabled || !e.Reached {
			t.Fatalf("the entry %q is not a trigger the flow starts at", e.Node.Name)
		}
	}
	for _, f := range o.Findings {
		if f.Code == "" || f.Message == "" || f.Node != "" && o.Step(f.Node) == nil {
			t.Fatalf("a finding that says nothing: %+v", f)
		}
	}
}
