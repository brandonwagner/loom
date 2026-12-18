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
	"strings"
)

// KindMain is the kind of a connection that carries the flow of items from
// one node to the next. Every other kind joins a part to an AI node.
const KindMain = "main"

// Workflow is one n8n workflow as its export gives it.
type Workflow struct {
	// ID is the workflow's id. An export may write it as a string or as a
	// number; a number is kept as its text.
	ID     string
	Name   string
	Active bool
	// ExecutionOrder is settings.executionOrder as written ("v0" or "v1"),
	// or empty when the file has none.
	ExecutionOrder string
	// Nodes holds every node in the order of the file.
	Nodes []*Node
	// Connections holds every connection in the order of the file: by
	// source node, then kind, then output, then position in the output's
	// list.
	Connections []Connection

	byName map[string]*Node
}

// Node returns the node with the given name, or nil when the workflow has
// none.
func (w *Workflow) Node(name string) *Node {
	if w.byName != nil {
		return w.byName[name]
	}
	for _, n := range w.Nodes {
		if n.Name == name {
			return n
		}
	}
	return nil
}

// OnError is what a node does when it fails.
type OnError string

const (
	// OnErrorStop stops the workflow. It is what a node does when the file
	// says nothing.
	OnErrorStop OnError = "stopWorkflow"
	// OnErrorContinueRegular goes on through the node's ordinary outputs.
	OnErrorContinueRegular OnError = "continueRegularOutput"
	// OnErrorContinueError goes on through the node's error output, which
	// n8n adds after the node's ordinary outputs.
	OnErrorContinueError OnError = "continueErrorOutput"
)

// Node is one node of a workflow.
type Node struct {
	// ID is the node's id, or empty when the file has none (exports of early
	// versions of n8n). A number is kept as its text.
	ID string
	// Name is unique in a workflow. Connections name a node by it.
	Name string
	// Type is the node type, such as "n8n-nodes-base.if".
	Type        string
	TypeVersion float64
	// Position is the node's place on the canvas. HasPosition is false when
	// the file gives none.
	Position    [2]float64
	HasPosition bool
	// Parameters is the node's settings as the JSON object the file has, or
	// nil when the file has none. The reader does not read into it.
	Parameters json.RawMessage
	Disabled   bool
	Notes      string
	// OnError is the node's onError setting. A file of an earlier version
	// that has continueOnFail: true and no onError reads as
	// OnErrorContinueRegular.
	OnError OnError
	// CredentialTypes are the types of the credentials the node uses, such
	// as "slackApi", sorted. The ids and names of the credentials are not
	// kept.
	CredentialTypes []string
}

// Connection joins one output of a node to one input of another.
type Connection struct {
	// From is the name of the source node.
	From string
	// Kind is the kind of the source's output: KindMain, or one of the AI
	// kinds such as "ai_tool".
	Kind string
	// Output is the number of the output among the source's outputs of this
	// kind, from 0.
	Output int
	// To is the name of the destination node.
	To string
	// ToKind is the kind of the destination's input, as the file gives it.
	ToKind string
	// Input is the number of the input among the destination's inputs of
	// that kind, from 0.
	Input int
}

// Limits bound what Parse reads. A field that is zero or less takes its
// value from DefaultLimits.
type Limits struct {
	// MaxBytes is the largest file.
	MaxBytes int
	// MaxDepth is the deepest nesting of objects and lists.
	MaxDepth int
	// MaxNodes is the largest number of nodes.
	MaxNodes int
	// MaxConnections is the largest number of connections.
	MaxConnections int
}

// DefaultLimits are the limits Parse uses for a field of Limits that is not
// set.
var DefaultLimits = Limits{
	MaxBytes:       8 << 20,
	MaxDepth:       64,
	MaxNodes:       5000,
	MaxConnections: 50000,
}

func (l Limits) withDefaults() Limits {
	if l.MaxBytes <= 0 {
		l.MaxBytes = DefaultLimits.MaxBytes
	}
	if l.MaxDepth <= 0 {
		l.MaxDepth = DefaultLimits.MaxDepth
	}
	if l.MaxNodes <= 0 {
		l.MaxNodes = DefaultLimits.MaxNodes
	}
	if l.MaxConnections <= 0 {
		l.MaxConnections = DefaultLimits.MaxConnections
	}
	return l
}

// Code is the reason a file is refused.
type Code string

const (
	// CodeTooLarge: the file is beyond one of the Limits.
	CodeTooLarge Code = "N8N_TOO_LARGE"
	// CodeNotWorkflow: the file is not JSON, or is not one workflow object.
	CodeNotWorkflow Code = "N8N_NOT_A_WORKFLOW"
	// CodeMalformed: the file is a workflow object whose content the reader
	// cannot take. Error.Problems lists what it found.
	CodeMalformed Code = "N8N_MALFORMED"
)

// MaxProblems is the largest number of problems one Error lists. Error.Total
// counts the ones beyond it too.
const MaxProblems = 100

// Problem is one thing in the file that the reader cannot take.
type Problem struct {
	// Path is where it is in the file, such as `nodes[3].name` or
	// `connections["Start"].main[0][1].node`.
	Path string
	// Node is the name of the node it belongs to, when it belongs to one
	// that has a name.
	Node    string
	Message string
}

// Error is a refused file.
type Error struct {
	Code    Code
	Message string
	// Problems lists what the reader found, in the order of the file, up to
	// MaxProblems entries. It is empty for a refusal that is about the file
	// as a whole.
	Problems []Problem
	// Total is the number of problems the reader found, listed or not.
	Total int
}

// errorProblems is the number of problems the text of an Error spells out.
const errorProblems = 5

func (e *Error) Error() string {
	if len(e.Problems) == 0 {
		return fmt.Sprintf("%s: %s", e.Code, e.Message)
	}
	shown := e.Problems
	if len(shown) > errorProblems {
		shown = shown[:errorProblems]
	}
	parts := make([]string, 0, len(shown)+1)
	for _, p := range shown {
		parts = append(parts, p.Path+": "+p.Message)
	}
	if more := e.Total - len(shown); more > 0 {
		parts = append(parts, fmt.Sprintf("and %d more", more))
	}
	return fmt.Sprintf("%s: %s (%s)", e.Code, e.Message, strings.Join(parts, "; "))
}

func refuse(code Code, format string, args ...any) *Error {
	return &Error{Code: code, Message: fmt.Sprintf(format, args...)}
}
