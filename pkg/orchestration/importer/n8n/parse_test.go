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
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func readFixture(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", name))
	require.NoError(t, err)
	return data
}

// refusal parses data and returns the *Error it is refused with.
func refusal(t *testing.T, data string, lim Limits) *Error {
	t.Helper()
	w, err := Parse([]byte(data), lim)
	require.Error(t, err)
	assert.Nil(t, w)
	var e *Error
	require.True(t, errors.As(err, &e), "the error is %T, not *Error", err)
	return e
}

func TestParse_Workflow(t *testing.T) {
	w, err := Parse(readFixture(t, "triage.json"), Limits{})
	require.NoError(t, err)

	assert.Equal(t, "wf-0001", w.ID)
	assert.Equal(t, "Order triage", w.Name)
	assert.False(t, w.Active)
	assert.Equal(t, "v1", w.ExecutionOrder)

	names := make([]string, 0, len(w.Nodes))
	for _, n := range w.Nodes {
		names = append(names, n.Name)
	}
	assert.Equal(t, []string{"Start", "Is large order", "Notify sales", "Hold", "Join", "Summarize", "Model", "Note"}, names,
		"nodes keep the order of the file")

	branch := w.Node("Is large order")
	require.NotNil(t, branch)
	assert.Equal(t, "n2", branch.ID)
	assert.Equal(t, "n8n-nodes-base.if", branch.Type)
	assert.InDelta(t, 2.2, branch.TypeVersion, 1e-9)
	assert.True(t, branch.HasPosition)
	assert.Equal(t, [2]float64{220, 0}, branch.Position)
	assert.JSONEq(t, `{"conditions":{"combinator":"and"}}`, string(branch.Parameters))
	assert.Equal(t, OnErrorStop, branch.OnError, "a node that says nothing stops the workflow")
	assert.Empty(t, branch.CredentialTypes)

	notify := w.Node("Notify sales")
	require.NotNil(t, notify)
	assert.Equal(t, OnErrorContinueError, notify.OnError)
	assert.Equal(t, []string{"slackApi", "slackOAuth2Api"}, notify.CredentialTypes, "credential types are sorted")
	assert.JSONEq(t, `{"text":"={{ $json.total }}"}`, string(notify.Parameters), "an expression is kept as text")

	hold := w.Node("Hold")
	require.NotNil(t, hold)
	assert.True(t, hold.Disabled)
	assert.Equal(t, "Review window", hold.Notes)
	assert.Equal(t, [2]float64{440, 100.5}, hold.Position)

	assert.Equal(t, OnErrorContinueRegular, w.Node("Summarize").OnError,
		"continueOnFail with no onError reads as the regular output")
	assert.Nil(t, w.Node("no such node"))

	assert.Equal(t, []Connection{
		{From: "Start", Kind: "main", Output: 0, To: "Is large order", ToKind: "main", Input: 0},
		{From: "Is large order", Kind: "main", Output: 0, To: "Notify sales", ToKind: "main", Input: 0},
		{From: "Is large order", Kind: "main", Output: 1, To: "Hold", ToKind: "main", Input: 0},
		{From: "Notify sales", Kind: "main", Output: 1, To: "Join", ToKind: "main", Input: 0},
		{From: "Hold", Kind: "main", Output: 0, To: "Join", ToKind: "main", Input: 1},
		{From: "Join", Kind: "main", Output: 0, To: "Summarize", ToKind: "main", Input: 0},
		{From: "Model", Kind: "ai_languageModel", Output: 0, To: "Summarize", ToKind: "ai_languageModel", Input: 0},
	}, w.Connections, "connections keep the order of the file, and a null output gives none")
}

// The ids and display names of credentials are in the fixture and must not
// be anywhere in what the reader hands on, except in a node's own
// parameters, which the fixture does not put them in.
func TestParse_DropsCredentialIDsAndNames(t *testing.T) {
	w, err := Parse(readFixture(t, "triage.json"), Limits{})
	require.NoError(t, err)

	var dump strings.Builder
	for _, n := range w.Nodes {
		fmt.Fprintf(&dump, "%+v %s\n", *n, n.Parameters)
	}
	for _, secretish := range []string{"Sales workspace", "Team key", `"17"`, `"18"`} {
		assert.NotContains(t, dump.String(), secretish)
	}
}

func TestParse_Accepts(t *testing.T) {
	tests := []struct {
		name  string
		data  string
		check func(t *testing.T, w *Workflow)
	}{
		{
			name: "no nodes and no connections key",
			data: `{"nodes": []}`,
			check: func(t *testing.T, w *Workflow) {
				assert.Empty(t, w.Nodes)
				assert.Empty(t, w.Connections)
			},
		},
		{
			name: "a byte order mark before the object",
			data: "\xEF\xBB\xBF" + `{"nodes": []}`,
		},
		{
			name: "ids written as numbers, from an early version",
			data: `{"id": 42, "nodes": [{"id": 7, "name": "A", "type": "t"}]}`,
			check: func(t *testing.T, w *Workflow) {
				assert.Equal(t, "42", w.ID)
				assert.Equal(t, "7", w.Nodes[0].ID)
			},
		},
		{
			name: "a node with only a name and a type",
			data: `{"nodes": [{"name": "A", "type": "t"}]}`,
			check: func(t *testing.T, w *Workflow) {
				n := w.Nodes[0]
				assert.Empty(t, n.ID)
				assert.False(t, n.HasPosition)
				assert.Nil(t, n.Parameters)
				assert.Equal(t, OnErrorStop, n.OnError)
			},
		},
		{
			name: "onError wins over continueOnFail",
			data: `{"nodes": [{"name": "A", "type": "t", "continueOnFail": true, "onError": "stopWorkflow"}]}`,
			check: func(t *testing.T, w *Workflow) {
				assert.Equal(t, OnErrorStop, w.Nodes[0].OnError)
			},
		},
		{
			name: "keys written as null are keys that are not there",
			data: `{"name": null, "settings": null, "connections": null,
				"nodes": [{"name": "A", "type": "t", "position": null, "parameters": null, "credentials": null, "notes": null}]}`,
			check: func(t *testing.T, w *Workflow) {
				assert.Empty(t, w.Name)
				assert.Nil(t, w.Nodes[0].Parameters)
			},
		},
		{
			name: "a node connected to itself, and two targets on one output",
			data: `{"nodes": [{"name": "A", "type": "t"}, {"name": "B", "type": "t"}],
				"connections": {"A": {"main": [[
					{"node": "A", "type": "main", "index": 0},
					{"node": "B", "type": "main", "index": 0}]]}}}`,
			check: func(t *testing.T, w *Workflow) {
				require.Len(t, w.Connections, 2)
				assert.Equal(t, "A", w.Connections[0].To)
				assert.Equal(t, "B", w.Connections[1].To)
			},
		},
		{
			name: "a name with a quote and a bracket in it",
			data: `{"nodes": [{"name": "say \"hi\" [1]", "type": "t"}, {"name": "B", "type": "t"}],
				"connections": {"say \"hi\" [1]": {"main": [[{"node": "B", "type": "main", "index": 0}]]}}}`,
			check: func(t *testing.T, w *Workflow) {
				require.Len(t, w.Connections, 1)
				assert.Equal(t, `say "hi" [1]`, w.Connections[0].From)
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w, err := Parse([]byte(tt.data), Limits{})
			require.NoError(t, err)
			require.NotNil(t, w)
			if tt.check != nil {
				tt.check(t, w)
			}
		})
	}
}

func TestParse_RefusesTheFile(t *testing.T) {
	tests := []struct {
		name    string
		data    string
		code    Code
		message string
	}{
		{"empty", ``, CodeNotWorkflow, "not JSON"},
		{"not JSON", `{"nodes": [`, CodeNotWorkflow, "not JSON"},
		{"text after the object", `{"nodes": []} {}`, CodeNotWorkflow, "not JSON"},
		{"a list of workflows", `[{"nodes": []}, {"nodes": []}]`, CodeNotWorkflow, "a list of 2 entries"},
		{"a string", `"workflow"`, CodeNotWorkflow, "a string, not a workflow object"},
		{"null", `null`, CodeNotWorkflow, "null, not a workflow object"},
		{"an object with no nodes", `{"name": "x"}`, CodeNotWorkflow, `no "nodes" list`},
		{"nodes written as null", `{"nodes": null}`, CodeNotWorkflow, `no "nodes" list`},
		{"nodes that is an object", `{"nodes": {}}`, CodeNotWorkflow, `"nodes" is an object, not a list`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := refusal(t, tt.data, Limits{})
			assert.Equal(t, tt.code, e.Code)
			assert.Contains(t, e.Message, tt.message)
			assert.Empty(t, e.Problems)
			assert.Equal(t, string(tt.code)+": "+e.Message, e.Error())
		})
	}
}

func TestParse_RefusesTheContent(t *testing.T) {
	// two wraps the nodes A and B round a connections object.
	two := func(connections string) string {
		return `{"nodes": [{"name": "A", "type": "t"}, {"name": "B", "type": "t"}], "connections": ` + connections + `}`
	}
	tests := []struct {
		name    string
		data    string
		path    string
		node    string
		message string
	}{
		{"a node that is not an object", `{"nodes": ["A"]}`, "nodes[0]", "", "must be an object, got a string"},
		{"a node with no name", `{"nodes": [{"type": "t"}]}`, "nodes[0].name", "", "is missing"},
		{"a node with an empty name", `{"nodes": [{"name": "  ", "type": "t"}]}`, "nodes[0].name", "", "is empty"},
		{"a name that is a number", `{"nodes": [{"name": 5, "type": "t"}]}`, "nodes[0].name", "", "must be a string, got a number"},
		{"a node with no type", `{"nodes": [{"name": "A"}]}`, "nodes[0].type", "A", "is missing"},
		{"two nodes with one name", `{"nodes": [{"name": "A", "type": "t"}, {"name": "A", "type": "u"}]}`,
			"nodes[1].name", "A", `also the name of nodes[0]`},
		{"a type version that is a string", `{"nodes": [{"name": "A", "type": "t", "typeVersion": "2"}]}`,
			"nodes[0].typeVersion", "A", "must be a number, got a string"},
		{"a type version beyond a float64", `{"nodes": [{"name": "A", "type": "t", "typeVersion": 1e999}]}`,
			"nodes[0].typeVersion", "A", "a number the reader does not hold: 1e999"},
		{"a position of three numbers", `{"nodes": [{"name": "A", "type": "t", "position": [1, 2, 3]}]}`,
			"nodes[0].position", "A", "must be a list of two numbers, got a list of 3"},
		{"a position with a string in it", `{"nodes": [{"name": "A", "type": "t", "position": [1, "2"]}]}`,
			"nodes[0].position", "A", "got a string in it"},
		{"a position that is an object", `{"nodes": [{"name": "A", "type": "t", "position": {"x": 1}}]}`,
			"nodes[0].position", "A", "must be a list of two numbers, got an object"},
		{"parameters that are a list", `{"nodes": [{"name": "A", "type": "t", "parameters": []}]}`,
			"nodes[0].parameters", "A", "must be an object, got a list"},
		{"disabled that is a string", `{"nodes": [{"name": "A", "type": "t", "disabled": "yes"}]}`,
			"nodes[0].disabled", "A", "must be true or false, got a string"},
		{"an onError the reader does not know", `{"nodes": [{"name": "A", "type": "t", "onError": "retry"}]}`,
			"nodes[0].onError", "A", `got "retry"`},
		{"credentials that are a list", `{"nodes": [{"name": "A", "type": "t", "credentials": []}]}`,
			"nodes[0].credentials", "A", "must be an object, got a list"},
		{"a key of a node written twice", `{"nodes": [{"name": "A", "type": "t", "type": "u"}]}`,
			"nodes[0].type", "", "the key is written twice"},
		{"a key of the workflow written twice", `{"nodes": [], "name": "x", "name": "y"}`,
			"name", "", "the key is written twice"},
		{"a workflow name that is a list", `{"nodes": [], "name": []}`, "name", "", "must be a string, got a list"},
		{"a workflow id that is an object", `{"nodes": [], "id": {}}`, "id", "", "must be a string or a number, got an object"},
		{"active that is a number", `{"nodes": [], "active": 1}`, "active", "", "must be true or false, got a number"},
		{"settings that are a list", `{"nodes": [], "settings": []}`, "settings", "", "must be an object, got a list"},
		{"an execution order that is a number", `{"nodes": [], "settings": {"executionOrder": 1}}`,
			"settings.executionOrder", "", "must be a string, got a number"},

		{"connections that are a list", two(`[]`), "connections", "", "must be an object, got a list"},
		{"a connection from a name no node has", two(`{"C": {"main": []}}`), `connections["C"]`, "", `no node of the file has the name "C"`},
		{"a source written twice", two(`{"A": {"main": []}, "A": {"main": []}}`), "connections.A", "", "the key is written twice"},
		{"a source whose value is a list", two(`{"A": []}`), `connections["A"]`, "A", "must be an object, got a list"},
		{"a kind that is empty", two(`{"A": {"": [[{"node": "B", "type": "main", "index": 0}]]}}`),
			`connections["A"][""]`, "A", "the kind of an output is empty"},
		{"a kind whose value is an object", two(`{"A": {"main": {}}}`), `connections["A"].main`, "A", "must be a list, got an object"},
		{"an output that is an object", two(`{"A": {"main": [{}]}}`), `connections["A"].main[0]`, "A", "must be a list, got an object"},
		{"a target that is a string", two(`{"A": {"main": [["B"]]}}`), `connections["A"].main[0][0]`, "A", "must be an object, got a string"},
		{"a target with no node", two(`{"A": {"main": [[{"type": "main", "index": 0}]]}}`),
			`connections["A"].main[0][0].node`, "A", "is missing"},
		{"a target no node has", two(`{"A": {"main": [null, [{"node": "C", "type": "main", "index": 0}]]}}`),
			`connections["A"].main[1][0].node`, "A", `no node of the file has the name "C"`},
		{"a target with no type", two(`{"A": {"main": [[{"node": "B", "index": 0}]]}}`),
			`connections["A"].main[0][0].type`, "A", "is missing"},
		{"a target with no index", two(`{"A": {"main": [[{"node": "B", "type": "main"}]]}}`),
			`connections["A"].main[0][0].index`, "A", "is missing"},
		{"an index that is a fraction", two(`{"A": {"main": [[{"node": "B", "type": "main", "index": 0.5}]]}}`),
			`connections["A"].main[0][0].index`, "A", "must be a whole number from 0, got 0.5"},
		{"an index below 0", two(`{"A": {"main": [[{"node": "B", "type": "main", "index": -1}]]}}`),
			`connections["A"].main[0][0].index`, "A", "must be a whole number from 0, got -1"},
		{"an index beyond an int32", two(`{"A": {"main": [[{"node": "B", "type": "main", "index": 4294967296}]]}}`),
			`connections["A"].main[0][0].index`, "A", "must be a whole number from 0"},
		{"an index that is a string", two(`{"A": {"main": [[{"node": "B", "type": "main", "index": "0"}]]}}`),
			`connections["A"].main[0][0].index`, "A", "must be a number, got a string"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := refusal(t, tt.data, Limits{})
			assert.Equal(t, CodeMalformed, e.Code)
			require.Len(t, e.Problems, 1, "problems: %+v", e.Problems)
			assert.Equal(t, 1, e.Total)
			p := e.Problems[0]
			assert.Equal(t, tt.path, p.Path)
			assert.Equal(t, tt.node, p.Node)
			assert.Contains(t, p.Message, tt.message)
			assert.Contains(t, e.Error(), tt.path+": "+p.Message)
		})
	}
}

// One refusal lists every problem of the file, in the order of the file.
func TestParse_ListsEveryProblem(t *testing.T) {
	e := refusal(t, `{
		"nodes": [
			{"name": "A"},
			{"type": "t"},
			{"name": "A", "type": "t"}
		],
		"connections": {
			"A": {"main": [[{"node": "Z", "type": "main", "index": 0}]]},
			"Y": {"main": [[{"node": "A", "type": "main", "index": 0}]]}
		}
	}`, Limits{})

	assert.Equal(t, CodeMalformed, e.Code)
	paths := make([]string, 0, len(e.Problems))
	for _, p := range e.Problems {
		paths = append(paths, p.Path)
	}
	assert.Equal(t, []string{
		"nodes[0].type",
		"nodes[1].name",
		"nodes[2].name",
		`connections["A"].main[0][0].node`,
		`connections["Y"]`,
	}, paths)
	assert.Equal(t, 5, e.Total)
	assert.Contains(t, e.Message, "5 problem(s)")
}

func TestParse_CapsTheListOfProblems(t *testing.T) {
	var b strings.Builder
	b.WriteString(`{"nodes": [`)
	const bad = MaxProblems + 20
	for i := 0; i < bad; i++ {
		if i > 0 {
			b.WriteString(",")
		}
		fmt.Fprintf(&b, `{"name": "n%d"}`, i)
	}
	b.WriteString(`]}`)

	e := refusal(t, b.String(), Limits{})
	assert.Equal(t, CodeMalformed, e.Code)
	assert.Len(t, e.Problems, MaxProblems)
	assert.Equal(t, bad, e.Total)
	assert.Contains(t, e.Error(), fmt.Sprintf("and %d more", bad-errorProblems))
}

func TestParse_Limits(t *testing.T) {
	chain := `{"nodes": [{"name": "A", "type": "t"}, {"name": "B", "type": "t"}, {"name": "C", "type": "t"}],
		"connections": {"A": {"main": [[
			{"node": "B", "type": "main", "index": 0},
			{"node": "C", "type": "main", "index": 0}]]}}}`

	tests := []struct {
		name    string
		data    string
		lim     Limits
		message string
	}{
		{"bytes", chain, Limits{MaxBytes: 10}, "the limit is 10"},
		{"nodes", chain, Limits{MaxNodes: 2}, "3 nodes; the limit is 2"},
		{"connections", chain, Limits{MaxConnections: 1}, "more than 1 connections"},
		{"depth", `{"nodes": [{"name": "A", "type": "t", "parameters": {"a": {"b": {"c": [1]}}}}]}`,
			Limits{MaxDepth: 6}, "7 deep; the limit is 6"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := refusal(t, tt.data, tt.lim)
			assert.Equal(t, CodeTooLarge, e.Code)
			assert.Contains(t, e.Message, tt.message)
		})
	}

	t.Run("at the limit", func(t *testing.T) {
		w, err := Parse([]byte(chain), Limits{MaxBytes: len(chain), MaxNodes: 3, MaxConnections: 2, MaxDepth: 7})
		require.NoError(t, err)
		assert.Len(t, w.Connections, 2)
	})

	t.Run("a field that is not set takes the default", func(t *testing.T) {
		assert.Equal(t, DefaultLimits, Limits{}.withDefaults())
		assert.Equal(t, DefaultLimits, Limits{MaxBytes: -1, MaxDepth: -1, MaxNodes: -1, MaxConnections: -1}.withDefaults())
		got := Limits{MaxNodes: 9}.withDefaults()
		assert.Equal(t, 9, got.MaxNodes)
		assert.Equal(t, DefaultLimits.MaxBytes, got.MaxBytes)
	})
}

func TestNesting(t *testing.T) {
	tests := []struct {
		data string
		want int
	}{
		{`1`, 0},
		{`{}`, 1},
		{`[[],[]]`, 2},
		{`{"a": [{"b": 1}]}`, 3},
		{`{"a": "[[[[{{{{"}`, 1},
		{`{"a": "\"[[[[", "b": "\\"}`, 1},
	}
	for _, tt := range tests {
		assert.Equal(t, tt.want, nesting([]byte(tt.data)), tt.data)
	}
}

func TestWorkflow_NodeWithoutIndex(t *testing.T) {
	a := &Node{Name: "A"}
	w := &Workflow{Nodes: []*Node{a}}
	assert.Same(t, a, w.Node("A"))
	assert.Nil(t, w.Node("B"))
}
