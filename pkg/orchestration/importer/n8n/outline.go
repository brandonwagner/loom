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
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// Role is the part a node plays in a workflow.
type Role string

const (
	// RoleTrigger starts the workflow.
	RoleTrigger Role = "trigger"
	// RoleDecision sends the flow down one of several outputs: If and Switch.
	RoleDecision Role = "decision"
	// RoleMerge joins branches: Merge.
	RoleMerge Role = "merge"
	// RoleWait pauses the workflow: Wait.
	RoleWait Role = "wait"
	// RoleLoop hands on its items a batch at a time: Loop Over Items
	// (splitInBatches).
	RoleLoop Role = "loop"
	// RoleSubworkflow runs another workflow: Execute Workflow.
	RoleSubworkflow Role = "subworkflow"
	// RoleStop ends the workflow with an error: Stop and Error.
	RoleStop Role = "stop"
	// RoleCode runs code the workflow carries: Code, and the Function and
	// Function Item nodes before it.
	RoleCode Role = "code"
	// RoleNoOp does nothing: No Operation.
	RoleNoOp Role = "noop"
	// RoleNote is a sticky note. It is not in the flow.
	RoleNote Role = "note"
	// RolePart is joined to another node by a connection that is not of
	// KindMain: the model, memory or tool of an AI node.
	RolePart Role = "part"
	// RoleAI is a node in the flow that has parts.
	RoleAI Role = "ai"
	// RoleAction is every other node.
	RoleAction Role = "action"
)

// The packages whose node types n8n ships. A type of another package is a
// community node.
const (
	packageBase      = "n8n-nodes-base."
	packageLangchain = "@n8n/n8n-nodes-langchain."
)

// roles gives the role of the node types that have one by their type alone.
var roles = map[string]Role{
	packageBase + "stickyNote":      RoleNote,
	packageBase + "if":              RoleDecision,
	packageBase + "switch":          RoleDecision,
	packageBase + "merge":           RoleMerge,
	packageBase + "wait":            RoleWait,
	packageBase + "splitInBatches":  RoleLoop,
	packageBase + "executeWorkflow": RoleSubworkflow,
	packageBase + "stopAndError":    RoleStop,
	packageBase + "code":            RoleCode,
	packageBase + "function":        RoleCode,
	packageBase + "functionItem":    RoleCode,
	packageBase + "noOp":            RoleNoOp,
}

// triggers are the trigger node types that do not have "trigger" in their
// type.
var triggers = map[string]bool{
	packageBase + "webhook":       true,
	packageBase + "emailReadImap": true,
	packageBase + "start":         true,
	packageBase + "cron":          true,
	packageBase + "interval":      true,
}

func isTrigger(typ string) bool {
	return triggers[typ] || strings.Contains(strings.ToLower(typ), "trigger")
}

// End is the other end of a connection: a node, and the number of the input
// or output of that node.
type End struct {
	Node  string
	Index int
}

// Output is one output of KindMain of a step.
type Output struct {
	Index int
	// Label is what the output stands for, where the outline can tell:
	// "true" and "false" of an If, "loop" and "done" of a Loop Over Items,
	// the name or the number of an output of a Switch, "error" of an error
	// output. It is empty for any other output.
	Label string
	// Error says the output takes the items the node failed on.
	Error bool
	// To lists the inputs the output goes to, in the order of the file.
	To []End
}

// Input is one input of KindMain of a step that the file wires.
type Input struct {
	Index int
	// From lists the outputs that go to the input, in the order of the file.
	From []End
}

// Part is a node joined to a step by a connection that is not of KindMain.
type Part struct {
	// Kind is the kind of the connection, such as "ai_languageModel".
	Kind string
	// Node is the name of the part.
	Node  string
	Input int
}

// Step is one node of a workflow with its role and its wiring.
type Step struct {
	Node *Node
	Role Role
	// Outputs lists, in the order of Index, each output of KindMain that the
	// node type is known to have or that the file wires.
	Outputs []Output
	// Inputs lists, in the order of Index, each input of KindMain that the
	// file wires.
	Inputs []Input
	// Parts lists the nodes joined to this one as parts, in the order of the
	// file.
	Parts []Part
	// PartOf names the nodes this one is a part of.
	PartOf []string
	// Reached says the flow gets to the step from a trigger that is not
	// disabled, or that the step is a part of a step it gets to.
	Reached bool
	// Expressions is the number of values in the node's parameters that are
	// n8n expressions: strings that begin with "=".
	Expressions int

	closes []string
}

// FindingCode names one kind of Finding.
type FindingCode string

const (
	// FindingNoTrigger: the workflow has no trigger that is not disabled.
	FindingNoTrigger FindingCode = "N8N_NO_TRIGGER"
	// FindingManyTriggers: the workflow has more than one such trigger.
	FindingManyTriggers FindingCode = "N8N_MANY_TRIGGERS"
	// FindingDisabled: the node is disabled. n8n does not run it, and hands
	// what comes to its first input on from its first output.
	FindingDisabled FindingCode = "N8N_DISABLED"
	// FindingUnreached: the flow does not get to the node from a trigger.
	FindingUnreached FindingCode = "N8N_UNREACHED"
	// FindingCommunityNode: the node type is not one n8n ships.
	FindingCommunityNode FindingCode = "N8N_COMMUNITY_NODE"
	// FindingPartInFlow: the node is a part of another node and is in the
	// flow as well.
	FindingPartInFlow FindingCode = "N8N_PART_IN_FLOW"
	// FindingFanOut: one output goes to more than one node.
	FindingFanOut FindingCode = "N8N_FAN_OUT"
	// FindingJoin: more than one output goes to one input of a node that is
	// not a Merge or a Loop Over Items.
	FindingJoin FindingCode = "N8N_JOIN_WITHOUT_MERGE"
	// FindingCycle: the flow comes back to a node it has been through, and
	// that node is not a Loop Over Items.
	FindingCycle FindingCode = "N8N_CYCLE"
	// FindingErrorOutputAssumed: the node has an error output, and the
	// outline does not know how many ordinary outputs its type has, so it
	// took the type to have one.
	FindingErrorOutputAssumed FindingCode = "N8N_ERROR_OUTPUT_ASSUMED"
)

// Finding is something about a workflow that whoever maps it has to decide
// on. It is not an error: Classify does not refuse a workflow.
type Finding struct {
	Code FindingCode
	// Node is the name of the node the finding is about, or empty when it is
	// about the workflow.
	Node    string
	Message string
}

// Outline is a workflow with the role and the wiring of each node.
type Outline struct {
	Workflow *Workflow
	// Steps holds one step for each node, in the order of the file.
	Steps []*Step
	// Entries are the triggers that are not disabled, in the order of the
	// file.
	Entries []*Step
	// Findings come in the order of the file, those about the workflow
	// first.
	Findings []Finding

	byName map[string]*Step
}

// Step returns the step of the node with the given name, or nil when the
// outline has none.
func (o *Outline) Step(name string) *Step {
	return o.byName[name]
}

// Classify gives each node of w a role and works out its wiring. It keeps
// what the file says: it does not take a disabled node out of the flow, and
// it does not follow a call to another workflow.
//
// A role comes from the node's type, except RolePart and RoleAI, which come
// from the connections. The labels of outputs come from what n8n's node
// types declare. For a Switch they are read from the node's parameters, for
// version 3 of the node only; an earlier Switch gets the number of each
// output.
func Classify(w *Workflow) *Outline {
	o := &Outline{Workflow: w, byName: make(map[string]*Step, len(w.Nodes))}
	for _, n := range w.Nodes {
		if n == nil || o.byName[n.Name] != nil {
			continue
		}
		s := &Step{Node: n}
		o.Steps = append(o.Steps, s)
		o.byName[n.Name] = s
	}

	inFlow := make(map[*Step]bool)
	for _, c := range w.Connections {
		from, to := o.byName[c.From], o.byName[c.To]
		if from == nil || to == nil || c.Output < 0 || c.Input < 0 {
			continue
		}
		if c.Kind != KindMain {
			to.Parts = append(to.Parts, Part{Kind: c.Kind, Node: c.From, Input: c.Input})
			if !contains(from.PartOf, c.To) {
				from.PartOf = append(from.PartOf, c.To)
			}
			continue
		}
		inFlow[from], inFlow[to] = true, true
		out := from.output(c.Output)
		out.To = append(out.To, End{Node: c.To, Index: c.Input})
		in := to.input(c.Input)
		in.From = append(in.From, End{Node: c.From, Index: c.Output})
	}

	assumed := make(map[*Step]bool)
	for _, s := range o.Steps {
		s.Role = roleOf(s)
		params := parameters(s.Node.Parameters)
		s.Expressions = expressions(params)
		assumed[s] = s.declare(params)
		if s.Role == RoleTrigger && !s.Node.Disabled {
			o.Entries = append(o.Entries, s)
		}
	}

	o.walk()

	switch len(o.Entries) {
	case 0:
		o.find(FindingNoTrigger, "", "the workflow has no trigger that is not disabled")
	case 1:
	default:
		o.find(FindingManyTriggers, "", "the workflow has %d triggers: %s", len(o.Entries), names(o.Entries))
	}
	for _, s := range o.Steps {
		name := s.Node.Name
		if s.Node.Disabled {
			o.find(FindingDisabled, name, "the node is disabled")
		}
		if !s.Reached && s.Role != RoleNote && s.Role != RolePart {
			o.find(FindingUnreached, name, "the flow does not get to the node from a trigger")
		}
		if t := s.Node.Type; !strings.HasPrefix(t, packageBase) && !strings.HasPrefix(t, packageLangchain) {
			o.find(FindingCommunityNode, name, "the node type %q is not one n8n ships", t)
		}
		if s.Role == RolePart && inFlow[s] {
			o.find(FindingPartInFlow, name, "the node is a part of %s and is in the flow as well", quoted(s.PartOf))
		}
		for _, out := range s.Outputs {
			if len(out.To) > 1 {
				o.find(FindingFanOut, name, "output %d goes to %d inputs", out.Index, len(out.To))
			}
		}
		if s.Role != RoleMerge && s.Role != RoleLoop {
			for _, in := range s.Inputs {
				if len(in.From) > 1 {
					o.find(FindingJoin, name, "%d outputs go to input %d", len(in.From), in.Index)
				}
			}
		}
		for _, back := range s.closes {
			o.find(FindingCycle, name, "the flow goes back from the node to %q", back)
		}
		if assumed[s] {
			o.find(FindingErrorOutputAssumed, name,
				"the node has an error output; the type %q is taken to have one ordinary output, so the error output is output 1", s.Node.Type)
		}
	}
	return o
}

func (o *Outline) find(code FindingCode, node, format string, args ...any) {
	o.Findings = append(o.Findings, Finding{Code: code, Node: node, Message: fmt.Sprintf(format, args...)})
}

func roleOf(s *Step) Role {
	typ := s.Node.Type
	switch {
	case roles[typ] == RoleNote:
		return RoleNote
	case isTrigger(typ):
		return RoleTrigger
	case len(s.PartOf) > 0:
		return RolePart
	case roles[typ] != "":
		return roles[typ]
	case len(s.Parts) > 0:
		return RoleAI
	}
	return RoleAction
}

// output returns the step's output with the given number, adding it when the
// step has none. Outputs stay in the order of Index. The list holds only the
// outputs in use, so a large number in a file does not make a large list.
func (s *Step) output(index int) *Output {
	i := sort.Search(len(s.Outputs), func(i int) bool { return s.Outputs[i].Index >= index })
	if i == len(s.Outputs) || s.Outputs[i].Index != index {
		s.Outputs = append(s.Outputs, Output{})
		copy(s.Outputs[i+1:], s.Outputs[i:])
		s.Outputs[i] = Output{Index: index}
	}
	return &s.Outputs[i]
}

func (s *Step) input(index int) *Input {
	i := sort.Search(len(s.Inputs), func(i int) bool { return s.Inputs[i].Index >= index })
	if i == len(s.Inputs) || s.Inputs[i].Index != index {
		s.Inputs = append(s.Inputs, Input{})
		copy(s.Inputs[i+1:], s.Inputs[i:])
		s.Inputs[i] = Input{Index: index}
	}
	return &s.Inputs[i]
}

// declare adds the outputs the step's node type is known to have, labels
// them, and marks the error output. It reports whether it had to assume the
// number of ordinary outputs to place the error output.
func (s *Step) declare(params map[string]any) (assumed bool) {
	labels, known := s.ordinary(params)
	for i, label := range labels {
		s.output(i).Label = label
	}
	if s.Node.Type == packageBase+"switch" {
		for i := range s.Outputs {
			if s.Outputs[i].Label == "" {
				s.Outputs[i].Label = strconv.Itoa(s.Outputs[i].Index)
			}
		}
	}
	if s.Node.OnError != OnErrorContinueError || s.Role == RoleNote || s.Role == RolePart {
		return false
	}
	at := len(labels)
	if !known {
		s.output(0)
		at = 1
	}
	out := s.output(at)
	out.Label, out.Error = "error", true
	return !known
}

// ordinary gives the labels of the node's ordinary outputs, one for each, and
// whether the outline knows how many the node type has.
func (s *Step) ordinary(params map[string]any) (labels []string, known bool) {
	if s.Role == RoleNote || s.Role == RolePart {
		return nil, true
	}
	switch s.Node.Type {
	case packageBase + "if":
		return []string{"true", "false"}, true
	case packageBase + "splitInBatches":
		switch v := s.Node.TypeVersion; {
		case v >= 3:
			return []string{"done", "loop"}, true
		case v >= 2:
			return []string{"loop", "done"}, true
		}
		return []string{""}, true
	case packageBase + "switch":
		if s.Node.TypeVersion >= 3 {
			return switchOutputs(params)
		}
		return nil, false
	case packageBase + "stopAndError":
		return nil, true
	}
	switch s.Role {
	case RoleMerge, RoleWait, RoleSubworkflow, RoleCode, RoleNoOp:
		return []string{""}, true
	}
	return nil, false
}

// maxSwitchOutputs is the largest number of outputs the outline reads from
// the parameters of a Switch.
const maxSwitchOutputs = 256

// switchOutputs gives the outputs of a Switch of version 3 as the node type
// works them out: one for each rule, named by the rule's outputKey or else
// numbered, then the fallback output when options.fallbackOutput is "extra";
// or, in the expression mode, numberOutputs of them. A name that is an
// expression is not taken: the output keeps its number.
func switchOutputs(params map[string]any) (labels []string, known bool) {
	if mode, _ := params["mode"].(string); mode == "expression" {
		n, ok := params["numberOutputs"].(float64)
		if !ok || n < 1 || n > maxSwitchOutputs || n != float64(int(n)) {
			return nil, false
		}
		for i := 0; i < int(n); i++ {
			labels = append(labels, strconv.Itoa(i))
		}
		return labels, true
	}
	var values []any
	if raw, has := params["rules"]; has {
		rules, ok := raw.(map[string]any)
		if !ok {
			return nil, false
		}
		if raw, has := rules["values"]; has {
			if values, ok = raw.([]any); !ok {
				return nil, false
			}
		}
	}
	if len(values) >= maxSwitchOutputs {
		return nil, false
	}
	for i, v := range values {
		rule, _ := v.(map[string]any)
		labels = append(labels, plain(rule["outputKey"], strconv.Itoa(i)))
	}
	options, _ := params["options"].(map[string]any)
	if extra, _ := options["fallbackOutput"].(string); extra == "extra" {
		labels = append(labels, plain(options["renameFallbackOutput"], "Fallback"))
	}
	return labels, true
}

// plain returns v when it is a string that is not empty and not an
// expression, and otherwise the fallback.
func plain(v any, fallback string) string {
	s, _ := v.(string)
	if s == "" || strings.HasPrefix(s, "=") {
		return fallback
	}
	return s
}

func parameters(raw json.RawMessage) map[string]any {
	if len(raw) == 0 {
		return nil
	}
	var params map[string]any
	if err := json.Unmarshal(raw, &params); err != nil {
		return nil
	}
	return params
}

func expressions(v any) int {
	switch v := v.(type) {
	case string:
		if strings.HasPrefix(v, "=") {
			return 1
		}
	case []any:
		n := 0
		for _, e := range v {
			n += expressions(e)
		}
		return n
	case map[string]any:
		n := 0
		for _, e := range v {
			n += expressions(e)
		}
		return n
	}
	return 0
}

// walk follows the flow from each entry. It marks the steps it gets to, with
// their parts, and records for each step the steps it goes back to.
func (o *Outline) walk() {
	const (
		unseen = iota
		open
		done
	)
	type frame struct {
		step    *Step
		out, to int
	}
	state := make(map[*Step]int, len(o.Steps))
	for _, entry := range o.Entries {
		if state[entry] != unseen {
			continue
		}
		state[entry] = open
		o.reach(entry)
		stack := []frame{{step: entry}}
		for len(stack) > 0 {
			f := &stack[len(stack)-1]
			s := f.step
			if f.out == len(s.Outputs) {
				state[s] = done
				stack = stack[:len(stack)-1]
				continue
			}
			if f.to == len(s.Outputs[f.out].To) {
				f.out, f.to = f.out+1, 0
				continue
			}
			next := o.byName[s.Outputs[f.out].To[f.to].Node]
			f.to++
			switch state[next] {
			case unseen:
				state[next] = open
				o.reach(next)
				stack = append(stack, frame{step: next})
			case open:
				if next.Role != RoleLoop && !contains(s.closes, next.Node.Name) {
					s.closes = append(s.closes, next.Node.Name)
				}
			}
		}
	}
}

// reach marks a step as reached, and with it its parts and theirs.
func (o *Outline) reach(s *Step) {
	s.Reached = true
	queue := []*Step{s}
	for len(queue) > 0 {
		s, queue = queue[0], queue[1:]
		for _, p := range s.Parts {
			if part := o.byName[p.Node]; part != nil && !part.Reached {
				part.Reached = true
				queue = append(queue, part)
			}
		}
	}
}

func contains(list []string, s string) bool {
	for _, e := range list {
		if e == s {
			return true
		}
	}
	return false
}

func names(steps []*Step) string {
	list := make([]string, 0, len(steps))
	for _, s := range steps {
		list = append(list, s.Node.Name)
	}
	return quoted(list)
}

func quoted(list []string) string {
	parts := make([]string, 0, len(list))
	for _, s := range list {
		parts = append(parts, strconv.Quote(s))
	}
	return strings.Join(parts, ", ")
}
