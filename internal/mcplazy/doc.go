// Package mcplazy starts a pane's local MCP servers only when they are used.
//
// Claude Code starts one process per stdio MCP server for every pane, whether
// or not the pane ever calls a tool: about eight processes and 320 MB each on
// a normal setup. This package puts a loopback HTTP endpoint in front of them.
// A pane is launched with an extra --mcp-config in which every stdio server
// keeps its NAME and points at that endpoint, so tool names, permissions and
// skills stay valid. The tool list is answered from a cache; the first real
// call starts the one server it is for, in the pane's directory and with the
// pane's environment, and ten quiet minutes end it again.
//
// Three properties the rest relies on, all measured against Claude Code
// 2.1.358 (docs/superpowers/specs/2026-12-26-mcp-on-demand-design.md):
//
//   - An entry in --mcp-config replaces the one of the same name from user,
//     local, project and plugin scope, without --strict-mcp-config. Remote
//     servers and claude.ai connectors therefore stay untouched.
//   - A plain JSON answer is cut off after 60 seconds, an event stream is not.
//     Everything that may wait for a cold start is answered as a stream.
//   - A silent call to an HTTP server is aborted after five minutes unless the
//     entry has its own "timeout"; stdio servers get thirty.
//
// Whatever this package is not sure about it leaves to Claude Code, which then
// starts the server itself as before. That goes above all for a server from a
// project's .mcp.json the user has not approved: starting it here would run a
// cloned repository's command without the question Claude Code asks first.
package mcplazy
