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
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// outline parses data and classifies the workflow.
func outline(t *testing.T, data string) *Outline {
	t.Helper()
	w, err := Parse([]byte(data), Limits{})
	require.NoError(t, err)
	return Classify(w)
}

// flow writes a workflow of nodes and connections. A node is its JSON
// without the name; a wire is "From:output>To:input".
func flow(nodes map[string]string, order []string, wires ...string) string {
	var b strings.Builder
	b.WriteString(`{"nodes": [`)
	for i, name := range order {
		if i > 0 {
			b.WriteString(",")
		}
		fmt.Fprintf(&b, `{"name": %q, %s}`, name, nodes[name])
	}
	b.WriteString(`], "connections": {`)
	type key struct{ from, kind string }
	var keys []key
	outs := map[key]map[int][]string{}
	for _, wire := range wires {
		var from, to, kind string
		var out, in int
		kind = KindMain
		left, right, _ := strings.Cut(wire, ">")
		if k, rest, ok := strings.Cut(left, "/"); ok {
			kind, left = k, rest
		}
		from, o, _ := strings.Cut(left, ":")
		to, n, _ := strings.Cut(right, ":")
		_, _ = fmt.Sscan(o, &out)
		_, _ = fmt.Sscan(n, &in)
		k := key{from, kind}
		if outs[k] == nil {
			outs[k] = map[int][]string{}
			keys = append(keys, k)
		}
		outs[k][out] = append(outs[k][out], fmt.Sprintf(`{"node": %q, "type": %q, "index": %d}`, to, kind, in))
	}
	byFrom := map[string][]string{}
	var froms []string
	for _, k := range keys {
		top := 0
		for out := range outs[k] {
			if out > top {
				top = out
			}
		}
		lists := make([]string, top+1)
		for i := range lists {
			lists[i] = "[" + strings.Join(outs[k][i], ",") + "]"
		}
		if byFrom[k.from] == nil {
			froms = append(froms, k.from)
		}
		byFrom[k.from] = append(byFrom[k.from], fmt.Sprintf(`%q: [%s]`, k.kind, strings.Join(lists, ",")))
	}
	for i, from := range froms {
		if i > 0 {
			b.WriteString(",")
		}
		fmt.Fprintf(&b, `%q: {%s}`, from, strings.Join(byFrom[from], ","))
	}
	b.WriteString(`}}`)
	return b.String()
}

func node(typ string, rest ...string) string {
	return strings.Join(append([]string{fmt.Sprintf(`"type": %q`, typ)}, rest...), ", ")
}

func codes(o *Outline) []string {
	list := make([]string, 0, len(o.Findings))
	for _, f := range o.Findings {
		if f.Node == "" {
			list = append(list, string(f.Code))
			continue
		}
		list = append(list, string(f.Code)+" "+f.Node)
	}
	return list
}

func TestClassify_Workflow(t *testing.T) {
	o := outline(t, string(readFixture(t, "triage.json")))

	got := map[string]Role{}
	for _, s := range o.Steps {
		got[s.Node.Name] = s.Role
	}
	assert.Equal(t, map[string]Role{
		"Start":          RoleTrigger,
		"Is large order": RoleDecision,
		"Notify sales":   RoleAction,
		"Hold":           RoleWait,
		"Join":           RoleMerge,
		"Summarize":      RoleAI,
		"Model":          RolePart,
		"Note":           RoleNote,
	}, got)
	require.Len(t, o.Steps, 8)
	assert.Equal(t, "Start", o.Steps[0].Node.Name, "steps keep the order of the file")

	require.Len(t, o.Entries, 1)
	assert.Same(t, o.Step("Start"), o.Entries[0])
	assert.Nil(t, o.Step("Nobody"))

	assert.Equal(t, []Output{
		{Index: 0, Label: "true", To: []End{{Node: "Notify sales", Index: 0}}},
		{Index: 1, Label: "false", To: []End{{Node: "Hold", Index: 0}}},
	}, o.Step("Is large order").Outputs)

	notify := o.Step("Notify sales")
	assert.Equal(t, []Output{
		{Index: 0},
		{Index: 1, Label: "error", Error: true, To: []End{{Node: "Join", Index: 0}}},
	}, notify.Outputs, "the error output comes after the ordinary one")
	assert.Equal(t, 1, notify.Expressions)

	assert.Equal(t, []Input{
		{Index: 0, From: []End{{Node: "Notify sales", Index: 1}}},
		{Index: 1, From: []End{{Node: "Hold", Index: 0}}},
	}, o.Step("Join").Inputs)

	assert.Equal(t, []Part{{Kind: "ai_languageModel", Node: "Model"}}, o.Step("Summarize").Parts)
	assert.Equal(t, []string{"Summarize"}, o.Step("Model").PartOf)
	assert.Empty(t, o.Step("Model").Outputs, "a part has no outputs in the flow")

	for _, s := range o.Steps {
		assert.Equal(t, s.Role != RoleNote, s.Reached, s.Node.Name)
	}
	assert.Equal(t, []string{
		"N8N_ERROR_OUTPUT_ASSUMED Notify sales",
		"N8N_DISABLED Hold",
	}, codes(o))
}

func TestClassify_Roles(t *testing.T) {
	tests := []struct {
		typ  string
		want Role
	}{
		{"n8n-nodes-base.manualTrigger", RoleTrigger},
		{"n8n-nodes-base.scheduleTrigger", RoleTrigger},
		{"n8n-nodes-base.executeWorkflowTrigger", RoleTrigger},
		{"n8n-nodes-base.webhook", RoleTrigger},
		{"n8n-nodes-base.cron", RoleTrigger},
		{"n8n-nodes-base.start", RoleTrigger},
		{"@n8n/n8n-nodes-langchain.chatTrigger", RoleTrigger},
		{"n8n-nodes-base.if", RoleDecision},
		{"n8n-nodes-base.switch", RoleDecision},
		{"n8n-nodes-base.merge", RoleMerge},
		{"n8n-nodes-base.wait", RoleWait},
		{"n8n-nodes-base.splitInBatches", RoleLoop},
		{"n8n-nodes-base.executeWorkflow", RoleSubworkflow},
		{"n8n-nodes-base.stopAndError", RoleStop},
		{"n8n-nodes-base.code", RoleCode},
		{"n8n-nodes-base.function", RoleCode},
		{"n8n-nodes-base.functionItem", RoleCode},
		{"n8n-nodes-base.noOp", RoleNoOp},
		{"n8n-nodes-base.stickyNote", RoleNote},
		{"n8n-nodes-base.respondToWebhook", RoleAction},
		{"n8n-nodes-base.httpRequest", RoleAction},
		{"@n8n/n8n-nodes-langchain.agent", RoleAction},
	}
	for _, tt := range tests {
		t.Run(tt.typ, func(t *testing.T) {
			o := Classify(&Workflow{Nodes: []*Node{{Name: "A", Type: tt.typ}}})
			require.Len(t, o.Steps, 1)
			assert.Equal(t, tt.want, o.Steps[0].Role)
		})
	}
}

func TestClassify_RolesFromConnections(t *testing.T) {
	nodes := map[string]string{
		"Start": node("n8n-nodes-base.manualTrigger"),
		"Agent": node("@n8n/n8n-nodes-langchain.agent"),
		"Tool":  node("n8n-nodes-base.code"),
		"Store": node("@n8n/n8n-nodes-langchain.vectorStoreInMemory"),
		"Embed": node("@n8n/n8n-nodes-langchain.embeddingsOpenAi"),
	}
	o := outline(t, flow(nodes, []string{"Start", "Agent", "Tool", "Store", "Embed"},
		"Start:0>Agent:0",
		"ai_tool/Tool:0>Agent:0",
		"ai_tool/Store:0>Agent:0",
		"ai_embedding/Embed:0>Store:0",
	))

	assert.Equal(t, RoleAI, o.Step("Agent").Role)
	assert.Equal(t, RolePart, o.Step("Tool").Role, "a part is a part whatever its type")
	assert.Equal(t, RolePart, o.Step("Store").Role, "a part that has parts is still a part")
	assert.Equal(t, []Part{{Kind: "ai_embedding", Node: "Embed"}}, o.Step("Store").Parts)
	assert.True(t, o.Step("Embed").Reached, "the part of a part of a reached step is reached")
	assert.Empty(t, o.Findings)
}

func TestClassify_Outputs(t *testing.T) {
	const start = "n8n-nodes-base.manualTrigger"
	tests := []struct {
		name  string
		node  string
		wires []string
		want  []Output
	}{
		{
			name: "an If with nothing wired still has both outputs",
			node: node("n8n-nodes-base.if"),
			want: []Output{{Index: 0, Label: "true"}, {Index: 1, Label: "false"}},
		},
		{
			name: "an If with an error output",
			node: node("n8n-nodes-base.if", `"onError": "continueErrorOutput"`),
			want: []Output{{Index: 0, Label: "true"}, {Index: 1, Label: "false"}, {Index: 2, Label: "error", Error: true}},
		},
		{
			name: "a loop of version 3",
			node: node("n8n-nodes-base.splitInBatches", `"typeVersion": 3`),
			want: []Output{{Index: 0, Label: "done"}, {Index: 1, Label: "loop"}},
		},
		{
			name: "a loop of version 2 has them the other way",
			node: node("n8n-nodes-base.splitInBatches", `"typeVersion": 2`),
			want: []Output{{Index: 0, Label: "loop"}, {Index: 1, Label: "done"}},
		},
		{
			name: "a loop of version 1 has one output",
			node: node("n8n-nodes-base.splitInBatches", `"typeVersion": 1`),
			want: []Output{{Index: 0}},
		},
		{
			name: "a switch by rules",
			node: node("n8n-nodes-base.switch", `"typeVersion": 3.2`,
				`"parameters": {"rules": {"values": [{"outputKey": "high"}, {}, {"outputKey": "={{ $json.k }}"}]}}`),
			want: []Output{{Index: 0, Label: "high"}, {Index: 1, Label: "1"}, {Index: 2, Label: "2"}},
		},
		{
			name: "a switch with a fallback output",
			node: node("n8n-nodes-base.switch", `"typeVersion": 3`,
				`"parameters": {"rules": {"values": [{"outputKey": "a"}]}, "options": {"fallbackOutput": "extra"}}`),
			want: []Output{{Index: 0, Label: "a"}, {Index: 1, Label: "Fallback"}},
		},
		{
			name: "a switch with a fallback output that has a name",
			node: node("n8n-nodes-base.switch", `"typeVersion": 3`,
				`"parameters": {"rules": {"values": [{}]}, "options": {"fallbackOutput": "extra", "renameFallbackOutput": "other"}}`),
			want: []Output{{Index: 0, Label: "0"}, {Index: 1, Label: "other"}},
		},
		{
			name: "a switch whose fallback is not an output",
			node: node("n8n-nodes-base.switch", `"typeVersion": 3`,
				`"parameters": {"rules": {"values": [{}]}, "options": {"fallbackOutput": "none"}}`),
			want: []Output{{Index: 0, Label: "0"}},
		},
		{
			name: "a switch by expression",
			node: node("n8n-nodes-base.switch", `"typeVersion": 3`,
				`"parameters": {"mode": "expression", "numberOutputs": 3}`),
			want: []Output{{Index: 0, Label: "0"}, {Index: 1, Label: "1"}, {Index: 2, Label: "2"}},
		},
		{
			name: "a switch by expression with too many outputs has the ones wired",
			node: node("n8n-nodes-base.switch", `"typeVersion": 3`,
				`"parameters": {"mode": "expression", "numberOutputs": 1e9}`),
			wires: []string{"N:2>End:0"},
			want:  []Output{{Index: 2, Label: "2", To: []End{{Node: "End", Index: 0}}}},
		},
		{
			name: "a switch whose rules are not rules has the ones wired",
			node: node("n8n-nodes-base.switch", `"typeVersion": 3`,
				`"parameters": {"rules": "={{ $json.rules }}"}`),
			wires: []string{"N:1>End:0"},
			want:  []Output{{Index: 1, Label: "1", To: []End{{Node: "End", Index: 0}}}},
		},
		{
			name:  "a switch before version 3 has the ones wired, numbered",
			node:  node("n8n-nodes-base.switch", `"typeVersion": 1`, `"parameters": {"rules": {"values": [{"outputKey": "a"}]}}`),
			wires: []string{"N:3>End:0"},
			want:  []Output{{Index: 3, Label: "3", To: []End{{Node: "End", Index: 0}}}},
		},
		{
			name: "a stop has none",
			node: node("n8n-nodes-base.stopAndError"),
			want: nil,
		},
		{
			name: "a wait has one",
			node: node("n8n-nodes-base.wait", `"onError": "continueErrorOutput"`),
			want: []Output{{Index: 0}, {Index: 1, Label: "error", Error: true}},
		},
		{
			name:  "an action has the ones wired",
			node:  node("n8n-nodes-base.compareDatasets"),
			wires: []string{"N:3>End:0", "N:1>End:0"},
			want: []Output{
				{Index: 1, To: []End{{Node: "End", Index: 0}}},
				{Index: 3, To: []End{{Node: "End", Index: 0}}},
			},
		},
		{
			name: "an action with nothing wired has none",
			node: node("n8n-nodes-base.set"),
			want: nil,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			nodes := map[string]string{"Start": node(start), "N": tt.node, "End": node("n8n-nodes-base.noOp")}
			o := outline(t, flow(nodes, []string{"Start", "N", "End"}, append([]string{"Start:0>N:0"}, tt.wires...)...))
			assert.Equal(t, tt.want, o.Step("N").Outputs)
		})
	}
}

func TestClassify_ALargeIndexMakesNoLargeList(t *testing.T) {
	o := outline(t, `{"nodes": [{"name": "A", "type": "n8n-nodes-base.manualTrigger"}, {"name": "B", "type": "n8n-nodes-base.merge"}],
		"connections": {"A": {"main": [[{"node": "B", "type": "main", "index": 2000000000}]]}}}`)
	assert.Equal(t, []Input{{Index: 2000000000, From: []End{{Node: "A", Index: 0}}}}, o.Step("B").Inputs)
}

func TestClassify_Findings(t *testing.T) {
	const (
		start = "n8n-nodes-base.manualTrigger"
		set   = "n8n-nodes-base.set"
	)
	tests := []struct {
		name  string
		nodes map[string]string
		order []string
		wires []string
		want  []string
	}{
		{
			name:  "no trigger",
			nodes: map[string]string{"A": node(set)},
			order: []string{"A"},
			want:  []string{"N8N_NO_TRIGGER", "N8N_UNREACHED A"},
		},
		{
			name:  "a trigger that is disabled is not one",
			nodes: map[string]string{"T": node(start, `"disabled": true`)},
			order: []string{"T"},
			want:  []string{"N8N_NO_TRIGGER", "N8N_DISABLED T", "N8N_UNREACHED T"},
		},
		{
			name:  "two triggers",
			nodes: map[string]string{"T": node(start), "U": node("n8n-nodes-base.webhook"), "A": node(set)},
			order: []string{"T", "U", "A"},
			wires: []string{"T:0>A:0", "U:0>A:0"},
			want:  []string{"N8N_MANY_TRIGGERS", "N8N_JOIN_WITHOUT_MERGE A"},
		},
		{
			name:  "a node the flow does not get to, and a note",
			nodes: map[string]string{"T": node(start), "A": node(set), "B": node(set), "N": node("n8n-nodes-base.stickyNote")},
			order: []string{"T", "A", "B", "N"},
			wires: []string{"A:0>B:0"},
			want:  []string{"N8N_UNREACHED A", "N8N_UNREACHED B"},
		},
		{
			name:  "the flow goes through a disabled node",
			nodes: map[string]string{"T": node(start), "A": node(set, `"disabled": true`), "B": node(set)},
			order: []string{"T", "A", "B"},
			wires: []string{"T:0>A:0", "A:0>B:0"},
			want:  []string{"N8N_DISABLED A"},
		},
		{
			name:  "a community node",
			nodes: map[string]string{"T": node(start), "A": node("n8n-nodes-acme.widget")},
			order: []string{"T", "A"},
			wires: []string{"T:0>A:0"},
			want:  []string{"N8N_COMMUNITY_NODE A"},
		},
		{
			name:  "a part that is in the flow",
			nodes: map[string]string{"T": node(start), "A": node("@n8n/n8n-nodes-langchain.agent"), "P": node(set)},
			order: []string{"T", "A", "P"},
			wires: []string{"T:0>A:0", "ai_tool/P:0>A:0", "A:0>P:0"},
			want:  []string{"N8N_PART_IN_FLOW P"},
		},
		{
			name:  "one output to two nodes",
			nodes: map[string]string{"T": node(start), "A": node(set), "B": node(set)},
			order: []string{"T", "A", "B"},
			wires: []string{"T:0>A:0", "T:0>B:0"},
			want:  []string{"N8N_FAN_OUT T"},
		},
		{
			name:  "two outputs to one input of a merge",
			nodes: map[string]string{"T": node(start), "I": node("n8n-nodes-base.if"), "M": node("n8n-nodes-base.merge")},
			order: []string{"T", "I", "M"},
			wires: []string{"T:0>I:0", "I:0>M:0", "I:1>M:0"},
			want:  nil,
		},
		{
			name:  "a retry that goes back",
			nodes: map[string]string{"T": node(start), "A": node(set), "I": node("n8n-nodes-base.if")},
			order: []string{"T", "A", "I"},
			wires: []string{"T:0>A:0", "A:0>I:0", "I:1>A:0"},
			want:  []string{"N8N_JOIN_WITHOUT_MERGE A", "N8N_CYCLE I"},
		},
		{
			name:  "a node that goes to itself",
			nodes: map[string]string{"T": node(start), "A": node(set)},
			order: []string{"T", "A"},
			wires: []string{"T:0>A:0", "A:0>A:0"},
			want:  []string{"N8N_JOIN_WITHOUT_MERGE A", "N8N_CYCLE A"},
		},
		{
			name: "a loop over items is not a cycle",
			nodes: map[string]string{"T": node(start), "L": node("n8n-nodes-base.splitInBatches", `"typeVersion": 3`),
				"A": node(set), "B": node(set)},
			order: []string{"T", "L", "A", "B"},
			wires: []string{"T:0>L:0", "L:1>A:0", "A:0>L:0", "L:0>B:0"},
			want:  nil,
		},
		{
			name:  "branches that meet again are not a cycle",
			nodes: map[string]string{"T": node(start), "I": node("n8n-nodes-base.if"), "A": node(set), "M": node("n8n-nodes-base.merge")},
			order: []string{"T", "I", "A", "M"},
			wires: []string{"T:0>I:0", "I:0>A:0", "A:0>M:0", "I:1>M:1"},
			want:  nil,
		},
		{
			name:  "an error output on a type the outline knows",
			nodes: map[string]string{"T": node(start), "A": node("n8n-nodes-base.code", `"onError": "continueErrorOutput"`)},
			order: []string{"T", "A"},
			wires: []string{"T:0>A:0"},
			want:  nil,
		},
		{
			name:  "an error output on a type it does not know",
			nodes: map[string]string{"T": node(start), "A": node(set, `"onError": "continueErrorOutput"`)},
			order: []string{"T", "A"},
			wires: []string{"T:0>A:0"},
			want:  []string{"N8N_ERROR_OUTPUT_ASSUMED A"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			o := outline(t, flow(tt.nodes, tt.order, tt.wires...))
			if tt.want == nil {
				assert.Empty(t, o.Findings)
				return
			}
			assert.Equal(t, tt.want, codes(o))
			for _, f := range o.Findings {
				assert.NotEmpty(t, f.Message)
			}
		})
	}
}

func TestClassify_Expressions(t *testing.T) {
	o := outline(t, `{"nodes": [{"name": "A", "type": "n8n-nodes-base.set", "parameters": {
		"a": "={{ $json.x }}", "b": "plain", "c": ["=1", {"d": "=2", "e": 3}], "=key": "not a value"}}]}`)
	assert.Equal(t, 3, o.Step("A").Expressions)
}

// A workflow that is not from Parse can break what Parse holds. Classify
// leaves out what it cannot place.
func TestClassify_WorkflowNotFromParse(t *testing.T) {
	a := &Node{Name: "A", Type: "n8n-nodes-base.manualTrigger", Parameters: []byte(`not json`)}
	o := Classify(&Workflow{
		Nodes: []*Node{a, nil, {Name: "A", Type: "n8n-nodes-base.set"}},
		Connections: []Connection{
			{From: "A", Kind: KindMain, To: "Nobody"},
			{From: "Nobody", Kind: KindMain, To: "A"},
			{From: "A", Kind: KindMain, Output: -1, To: "A"},
			{From: "A", Kind: KindMain, To: "A", Input: -1},
		},
	})
	require.Len(t, o.Steps, 1)
	assert.Same(t, a, o.Steps[0].Node)
	assert.Empty(t, o.Steps[0].Outputs)
	assert.Empty(t, o.Steps[0].Inputs)
	assert.Zero(t, o.Steps[0].Expressions)
	assert.Empty(t, o.Findings)
}
