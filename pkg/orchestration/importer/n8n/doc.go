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

// Package n8n reads the JSON export of an n8n workflow into a graph of nodes
// and connections.
//
// It has two steps. Parse reads the file. Classify gives each node of the
// workflow a role (trigger, decision, merge, wait and so on) and works out
// its wiring, with a list of findings for whoever maps the workflow. Neither
// maps the graph to a loom workflow, and nothing in loom calls them yet.
//
// The input is untrusted. Parse bounds the size of the file, its nesting,
// the number of nodes and the number of connections (Limits). It runs
// nothing and fetches nothing: a node's parameters, with the expressions
// they hold, are kept as the JSON the file has (Node.Parameters).
//
// Credentials are not read. A node of an export names each credential it
// uses by a type, an id and a display name. The reader keeps the types
// (Node.CredentialTypes), which say what kind of account a node needs, and
// drops the ids and the names.
//
// What the reader takes from the file:
//
//   - The workflow's name, id, active flag and execution order.
//   - Every node, in the order of the file: its name, type, type version,
//     position, parameters, notes, whether it is disabled, and what it does
//     when it fails (Node.OnError).
//   - Every connection, in the order of the file. n8n writes a connection
//     under the name of its source node, then under the kind of the output
//     ("main" for the flow of items; "ai_tool", "ai_languageModel" and the
//     other kinds for the parts of an AI node), then by the number of the
//     output. An output with nothing connected is written as null and gives
//     no connection.
//
// A key the reader does not use is ignored: an export carries many, and they
// differ between versions of n8n. A key the reader uses must have the type
// it has in an export; a value of another type is refused.
//
// A file the reader cannot take is refused with an *Error. A refusal for the
// content of the file (CodeMalformed) lists every problem it found, each
// with its path in the file, up to MaxProblems of them. The reader refuses:
//
//   - a file that is not JSON, or is not one workflow object (a list of
//     workflows, as `n8n export:workflow --all` writes, is refused with the
//     number of its entries);
//   - a node with no name or no type, and two nodes with one name
//     (connections name a node by its name);
//   - a connection from or to a name that no node has, and one whose kind
//     is empty;
//   - a key written twice in an object the reader walks: the workflow, a
//     node, the connections, and the kinds and targets under them.
//
// These refusals are the reader's own rules. They have not been measured
// against a sample of real exports.
//
// Classify does not refuse a workflow. What it knows of a node type (which
// types are triggers, the outputs of If, Switch and Loop Over Items, where
// the error output goes) follows n8n's source as of December 2026. It knows
// the number of outputs of a few node types only; for any other type it
// lists the outputs the file wires, and says so in a finding when it has to
// place an error output (FindingErrorOutputAssumed).
package n8n
