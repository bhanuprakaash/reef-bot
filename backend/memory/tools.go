package memory

import (
	"encoding/json"

	"reefbot/protocol"
)

// Servers are the in-process MCP servers a run gets. Schemas stay literal JSON so their key order
// reaches the model unchanged.
func Servers() []protocol.Server {
	return []protocol.Server{
		{Name: "memory", Tools: []protocol.Tool{
			{
				Name: "remember",
				Description: "Save one fact for later as a dated line in a memory file (created if missing). " +
					"A fact that holds only for a while says until when, as a date: " +
					"'Omar Haddad covers billing until 2026-12-14'. On me.md, the owner's own file, the line " +
					"is saved too, unless the result says pending_approval: then it is a card they approve, and " +
					"nothing is written until they do.",
				InputSchema: json.RawMessage(`{"type":"object","properties":{"file":{"type":"string",` +
					`"description":"memory file, e.g. people.md"},"line":{"type":"string"}},` +
					`"required":["file","line"],"$schema":"http://json-schema.org/draft-07/schema#"}`),
			},
			{
				Name: "edit_memory",
				Description: "Change or remove text in a memory file. `old` must match exactly once; " +
					"empty `new` removes it. me.md is the owner's own file: a change to it is saved too, unless " +
					"the result says pending_approval: then it is a card they approve, and nothing is written " +
					"until they do.",
				InputSchema: json.RawMessage(`{"type":"object","properties":{"file":{"type":"string",` +
					`"description":"memory file, e.g. people.md"},"old":{"type":"string"},` +
					`"new":{"type":"string"}},"required":["file","old","new"],` +
					`"$schema":"http://json-schema.org/draft-07/schema#"}`),
			},
			{
				Name: "read_memory",
				Description: "Read a memory file listed in the index. With `query`, you get only its lines " +
					"that contain it (any case) and the file's first line: for one person or topic in a " +
					"big file.",
				InputSchema: json.RawMessage(`{"type":"object","properties":{"file":{"type":"string",` +
					`"description":"memory file, e.g. people.md"},"query":{"description":` +
					`"e.g. a name: Tomas","type":"string"},"cursor":{"description":` +
					`"next_cursor from the previous page, to read the rest","type":"string"}},` +
					`"required":["file"],"$schema":"http://json-schema.org/draft-07/schema#"}`),
			},
			{
				// run answers it from the store: this package holds only the memory's files.
				Name: "search_chat",
				Description: "Search the earlier messages of this chat, the owner's and your own, by words " +
					"in them. You are only shown the last few: use this when the owner refers to something " +
					"said before that isn't in them or in your memory files, before you say you don't " +
					"know. Returns the best matches with their dates.",
				InputSchema: json.RawMessage(`{"type":"object","properties":{"query":{"type":"string",` +
					`"description":"a few key words, e.g. plumber quote tap"}},"required":["query"],` +
					`"$schema":"http://json-schema.org/draft-07/schema#"}`),
			},
		}},
		{Name: "progress", Tools: []protocol.Tool{
			{
				Name: "save_progress",
				Description: "Keep unfinished work so a later chat can pick it up: a later chat starts with " +
					"only the last few messages. One item each. For a message the owner asked you to " +
					"draft, `text` is the message word for word. For a half-done task, `text` says what's " +
					"done and what's left. Not a step before sending: when they ask you to send or tell " +
					"someone, send it, and the approval card shows them the text. Pass `id` to replace an " +
					"item with its new version.",
				InputSchema: json.RawMessage(`{"type":"object","properties":{"about":{"type":"string",` +
					`"description":"one line: what it is and who it's for, e.g. 'Draft DM to Sam Kumar: ` +
					`on-call schedule by Monday'"},"text":{"type":"string"},"id":{"type":"string"}},` +
					`"required":["about","text"],"$schema":"http://json-schema.org/draft-07/schema#"}`),
			},
			{
				Name: "read_progress",
				Description: "Read an unfinished item listed in <progress>. Read a draft before sending it, " +
					"and send its text as it is.",
				InputSchema: json.RawMessage(`{"type":"object","properties":{"id":{"type":"string"},` +
					`"cursor":{"description":"next_cursor from the previous page, to read the rest",` +
					`"type":"string"}},"required":["id"],` +
					`"$schema":"http://json-schema.org/draft-07/schema#"}`),
			},
			{
				Name: "drop_progress",
				Description: "Remove an item the owner no longer wants, or a task that's finished. A draft " +
					"that was sent is removed for you.",
				InputSchema: json.RawMessage(`{"type":"object","properties":{"id":{"type":"string"}},` +
					`"required":["id"],"$schema":"http://json-schema.org/draft-07/schema#"}`),
			},
		}},
	}
}
