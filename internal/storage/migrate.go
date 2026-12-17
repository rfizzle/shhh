package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	sqlite "modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

// migrations is append-only: a new step goes at the end, and a released step
// is never inserted before, removed or edited, because the recorded version
// is a count and a store already past a position records whatever is put
// there as done without running it.
// See docs/capabilities/sessions-and-memory.md#an-upgrade-is-appended-never-inserted.
var migrations = []string{
	`CREATE TABLE IF NOT EXISTS chat_sessions (
		id         INTEGER PRIMARY KEY,
		name       TEXT NOT NULL UNIQUE,
		created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
		updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now'))
	);

	CREATE TABLE IF NOT EXISTS chat_messages (
		id         INTEGER PRIMARY KEY,
		session_id INTEGER NOT NULL REFERENCES chat_sessions(id) ON DELETE CASCADE,
		seq        INTEGER NOT NULL,
		role       TEXT NOT NULL,
		content    TEXT NOT NULL DEFAULT '',
		tool_calls TEXT,
		tool_call_id TEXT NOT NULL DEFAULT '',
		UNIQUE(session_id, seq)
	);

	CREATE TABLE IF NOT EXISTS requests (
		id          INTEGER PRIMARY KEY,
		created_at  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
		provider    TEXT NOT NULL,
		model       TEXT NOT NULL,
		prompt      TEXT NOT NULL DEFAULT '',
		command     TEXT NOT NULL DEFAULT '',
		action      TEXT NOT NULL DEFAULT '',
		ttft_ms     INTEGER,
		duration_ms INTEGER,
		tokens_in   INTEGER,
		tokens_out  INTEGER,
		success     INTEGER NOT NULL DEFAULT 1
	);

	CREATE TABLE IF NOT EXISTS snippets (
		id         INTEGER PRIMARY KEY,
		name       TEXT NOT NULL UNIQUE,
		command    TEXT NOT NULL,
		created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
		updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now'))
	);`,

	`ALTER TABLE requests ADD COLUMN exit_code INTEGER;`,

	`ALTER TABLE snippets ADD COLUMN description TEXT NOT NULL DEFAULT '';`,

	`ALTER TABLE requests ADD COLUMN rating INTEGER;`,

	`CREATE TABLE IF NOT EXISTS agent_sessions (
		id         INTEGER PRIMARY KEY,
		started_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
		ended_at   TEXT,
		kind       TEXT NOT NULL DEFAULT '',
		provider   TEXT NOT NULL,
		model      TEXT NOT NULL,
		turns      INTEGER NOT NULL DEFAULT 0,
		tokens_in  INTEGER NOT NULL DEFAULT 0,
		tokens_out INTEGER NOT NULL DEFAULT 0,
		est_cost   REAL NOT NULL DEFAULT 0
	);

	CREATE TABLE IF NOT EXISTS agent_events (
		id          INTEGER PRIMARY KEY,
		session_id  INTEGER NOT NULL REFERENCES agent_sessions(id) ON DELETE CASCADE,
		created_at  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
		kind        TEXT NOT NULL,
		tool        TEXT NOT NULL DEFAULT '',
		duration_ms INTEGER,
		outcome     TEXT NOT NULL DEFAULT '',
		reason      TEXT NOT NULL DEFAULT ''
	);

	CREATE INDEX IF NOT EXISTS idx_agent_events_session ON agent_events(session_id);`,

	`ALTER TABLE agent_sessions ADD COLUMN parent_id INTEGER REFERENCES agent_sessions(id);`,

	`ALTER TABLE chat_sessions ADD COLUMN parent_id INTEGER REFERENCES chat_sessions(id) ON DELETE SET NULL;`,

	`CREATE TABLE IF NOT EXISTS memories (
		id         INTEGER PRIMARY KEY,
		scope      TEXT NOT NULL,
		kind       TEXT NOT NULL,
		text       TEXT NOT NULL,
		provenance TEXT NOT NULL,
		created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
		updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now'))
	);

	CREATE INDEX IF NOT EXISTS idx_memories_scope ON memories(scope);`,

	`ALTER TABLE chat_messages ADD COLUMN attachments TEXT;`,

	`ALTER TABLE agent_events ADD COLUMN turn INTEGER NOT NULL DEFAULT 0;
	ALTER TABLE agent_events ADD COLUMN round INTEGER NOT NULL DEFAULT 0;
	ALTER TABLE agent_sessions ADD COLUMN version TEXT NOT NULL DEFAULT '';
	ALTER TABLE agent_sessions ADD COLUMN prompt_hash TEXT NOT NULL DEFAULT '';
	ALTER TABLE agent_sessions ADD COLUMN skills INTEGER NOT NULL DEFAULT 0;
	ALTER TABLE agent_sessions ADD COLUMN project TEXT NOT NULL DEFAULT '';
	ALTER TABLE agent_sessions ADD COLUMN chat_session TEXT NOT NULL DEFAULT '';`,

	`CREATE TABLE IF NOT EXISTS notes (
		id         INTEGER PRIMARY KEY,
		session    TEXT NOT NULL,
		author     TEXT NOT NULL,
		title      TEXT NOT NULL,
		body       TEXT NOT NULL,
		written_at TEXT NOT NULL
	);

	CREATE INDEX IF NOT EXISTS idx_notes_session ON notes(session);`,

	`CREATE TABLE IF NOT EXISTS mcp_trust (
		root        TEXT NOT NULL,
		name        TEXT NOT NULL,
		fingerprint TEXT NOT NULL,
		trusted_at  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
		PRIMARY KEY (root, name)
	);`,

	// A session's title is what a cheap model called it after its first
	// turn, kept apart from the name so a name the user typed is never
	// overwritten by one a model wrote
	// (docs/capabilities/sessions-and-memory.md#a-title-you-did-not-write).
	`ALTER TABLE chat_sessions ADD COLUMN title TEXT NOT NULL DEFAULT '';`,

	// An offer the person refused in a checkout. The answer lives here
	// rather than in the checkout for the reason the MCP trust above does:
	// an offer to write a file into a checkout cannot be recorded by
	// writing a file into that checkout
	// (docs/interface/surfaces.md#the-start-screen).
	`CREATE TABLE IF NOT EXISTS offers_declined (
		root        TEXT NOT NULL,
		offer       TEXT NOT NULL,
		declined_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
		PRIMARY KEY (root, offer)
	);`,

	// What a session was configured with, beside the prompt hash it already
	// carries. The columns have no default on purpose: a session recorded
	// before they existed reads as NULL — no answer — rather than as
	// whatever this build's defaults happen to be, which would put every
	// old session in today's cohort
	// (docs/capabilities/sessions-and-memory.md#what-a-session-ran-under).
	`ALTER TABLE agent_sessions ADD COLUMN mode TEXT;
	ALTER TABLE agent_sessions ADD COLUMN reasoning TEXT;
	ALTER TABLE agent_sessions ADD COLUMN max_rounds INTEGER;
	ALTER TABLE agent_sessions ADD COLUMN summary_model TEXT;
	ALTER TABLE agent_sessions ADD COLUMN summary_interval INTEGER;
	ALTER TABLE agent_sessions ADD COLUMN summary_enabled INTEGER;
	ALTER TABLE agent_sessions ADD COLUMN classifier_model TEXT;
	ALTER TABLE agent_sessions ADD COLUMN sandbox_profile TEXT;
	ALTER TABLE agent_sessions ADD COLUMN config_hash TEXT;`,
	`ALTER TABLE agent_sessions ADD COLUMN outcome TEXT;`,

	// A person's read on how a session went, beside the outcome the record
	// infers from how it ended. NULL is unrated, and it has to be
	// distinguishable from a thumbs-down: a column defaulted to 0 would
	// report every session anyone never got to as one somebody disliked
	// (docs/capabilities/sessions-and-memory.md#a-rating-is-how-you-check-the-inference).
	`ALTER TABLE agent_sessions ADD COLUMN rating INTEGER;`,

	// Whether the conversation in a slot was saved mid-turn, and where that
	// turn had got to. Nullable, because a slot written before the column
	// existed was not held — it was saved by a build that could not hold a
	// turn at all — and a default would open every one of them parked
	// (docs/capabilities/sessions-and-memory.md#a-held-turn-comes-back-held).
	`ALTER TABLE chat_sessions ADD COLUMN held TEXT;`,

	// What a conversation is opened again on: the summary its last
	// compaction wrote, and the commit the checkout was on when it was last
	// saved. Empty is the honest answer for both — a conversation that never
	// compacted has no summary, and one saved outside a repository was on no
	// commit — so unlike the mid-turn mark above these default rather than
	// being nullable
	// (docs/capabilities/sessions-and-memory.md#a-resumed-session-sees-the-tree-as-it-is).
	`ALTER TABLE chat_sessions ADD COLUMN summary TEXT NOT NULL DEFAULT '';
	ALTER TABLE chat_sessions ADD COLUMN head TEXT NOT NULL DEFAULT '';`,

	// What tells a session that is still running from one that crashed with
	// its end time never written. An open row — ended_at null — has always
	// meant both, so nothing could say whether another session had this
	// checkout open right now
	// (docs/capabilities/sessions-and-memory.md#a-session-knows-it-is-not-alone).
	//
	// The process id answers it and the heartbeat guards the id: ids are
	// reused, so a row whose process died without closing it would otherwise
	// be vouched for by whatever inherited its number. The checkout is
	// matched on the project fingerprint the row already carries, because
	// this table is content-free by construction and a workspace path is a
	// path.
	//
	// Both default to the values that mean "nothing was recorded", so a row
	// written before this reads as a session nobody can vouch for rather
	// than as a live one: an unknown pid never makes a sibling and is never
	// reconciled away.
	`ALTER TABLE agent_sessions ADD COLUMN pid INTEGER NOT NULL DEFAULT 0;
	ALTER TABLE agent_sessions ADD COLUMN heartbeat TEXT NOT NULL DEFAULT '';`,

	// Trust is the checkout's, not one server's. A repository names skills,
	// agent profiles, quality suites, hooks and servers, and all of them run
	// as whoever cloned it, so one answer per root replaces the per-server
	// one (docs/capabilities/approvals-and-safety.md#a-checkout-declares-what-it-runs).
	//
	// The old rows are carried so a checkout somebody already answered for
	// is still on record. Their fingerprints are not the new one — that
	// covered a single definition and this covers everything the checkout
	// declares — so the first session in such a checkout reads it as edited
	// and asks once. Widening a person's answer without asking would grant
	// trust over four kinds of thing they were never shown.
	`CREATE TABLE IF NOT EXISTS project_trust (
		root        TEXT NOT NULL PRIMARY KEY,
		fingerprint TEXT NOT NULL,
		trusted_at  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now'))
	);
	INSERT OR IGNORE INTO project_trust (root, fingerprint, trusted_at)
		SELECT root, MIN(fingerprint), MIN(trusted_at) FROM mcp_trust GROUP BY root;
	DROP TABLE mcp_trust;`,

	// A full-text index over everything anything is ever searched for: what
	// was said in a conversation, what a conversation was called, and the
	// prompt and the command a request was recorded under. Searching
	// used to be a wildcarded LIKE, which reads every row in the table and
	// gets slower in exactly the store a long-running user has
	// (docs/capabilities/sessions-and-memory.md#finding-a-conversation-again).
	//
	// Each index is external-content — the terms live here and the text
	// stays in the table it came from — so nothing is stored twice, and
	// triggers keep the two in step. A message appended to a conversation
	// costs the one index row it earns; a message deleted takes its row with
	// it, which is why the delete trigger names the old text: an
	// external-content index cannot look up a row that has already gone.
	//
	// The rebuild at the end of each is the backfill for a store that
	// already holds conversations, and it is the only time the whole table
	// is read.
	//
	// Two of the update triggers name the columns they watch, because the
	// rows they sit on are updated for other reasons: every autosave stamps
	// a session's time, and a command's exit code and rating are written
	// after the fact. Re-indexing a title or a prompt that did not change
	// would be work done on the busiest path in the store for no answer.
	`CREATE VIRTUAL TABLE chat_message_search USING fts5(
		content, content='chat_messages', content_rowid='id', tokenize='unicode61'
	);
	CREATE TRIGGER chat_messages_search_insert AFTER INSERT ON chat_messages BEGIN
		INSERT INTO chat_message_search (rowid, content) VALUES (new.id, new.content);
	END;
	CREATE TRIGGER chat_messages_search_delete AFTER DELETE ON chat_messages BEGIN
		INSERT INTO chat_message_search (chat_message_search, rowid, content)
			VALUES ('delete', old.id, old.content);
	END;
	CREATE TRIGGER chat_messages_search_update AFTER UPDATE ON chat_messages BEGIN
		INSERT INTO chat_message_search (chat_message_search, rowid, content)
			VALUES ('delete', old.id, old.content);
		INSERT INTO chat_message_search (rowid, content) VALUES (new.id, new.content);
	END;
	INSERT INTO chat_message_search (chat_message_search) VALUES ('rebuild');

	CREATE VIRTUAL TABLE chat_title_search USING fts5(
		title, content='chat_sessions', content_rowid='id', tokenize='unicode61'
	);
	CREATE TRIGGER chat_sessions_search_insert AFTER INSERT ON chat_sessions BEGIN
		INSERT INTO chat_title_search (rowid, title) VALUES (new.id, new.title);
	END;
	CREATE TRIGGER chat_sessions_search_delete AFTER DELETE ON chat_sessions BEGIN
		INSERT INTO chat_title_search (chat_title_search, rowid, title)
			VALUES ('delete', old.id, old.title);
	END;
	CREATE TRIGGER chat_sessions_search_update AFTER UPDATE OF title ON chat_sessions BEGIN
		INSERT INTO chat_title_search (chat_title_search, rowid, title)
			VALUES ('delete', old.id, old.title);
		INSERT INTO chat_title_search (rowid, title) VALUES (new.id, new.title);
	END;
	INSERT INTO chat_title_search (chat_title_search) VALUES ('rebuild');

	CREATE VIRTUAL TABLE request_search USING fts5(
		prompt, command, content='requests', content_rowid='id', tokenize='unicode61'
	);
	CREATE TRIGGER requests_search_insert AFTER INSERT ON requests BEGIN
		INSERT INTO request_search (rowid, prompt, command) VALUES (new.id, new.prompt, new.command);
	END;
	CREATE TRIGGER requests_search_delete AFTER DELETE ON requests BEGIN
		INSERT INTO request_search (request_search, rowid, prompt, command)
			VALUES ('delete', old.id, old.prompt, old.command);
	END;
	CREATE TRIGGER requests_search_update AFTER UPDATE OF prompt, command ON requests BEGIN
		INSERT INTO request_search (request_search, rowid, prompt, command)
			VALUES ('delete', old.id, old.prompt, old.command);
		INSERT INTO request_search (rowid, prompt, command) VALUES (new.id, new.prompt, new.command);
	END;
	INSERT INTO request_search (request_search) VALUES ('rebuild');`,

	// What a turn changed, kept past the sitting that changed it. The
	// changeset holds a turn's records in memory so the turn can be reviewed
	// and put back, and in memory is where they ended: closing the terminal
	// was the same act as accepting every edit the session had made
	// (docs/capabilities/coding-agent.md#a-turn-ends-with-what-changed).
	//
	// The rows hang off the slot the conversation is autosaved to, so a
	// conversation deleted or pruned takes its records with it and a resumed
	// one finds its own. The turn number is the one on the close row, which is
	// what a person types at /undo, so the pair is unique per slot.
	//
	// The bytes live apart from the rows that name them, addressed by their
	// digest: one file edited ten times in an afternoon is ten records over a
	// handful of distinct contents, and the before side of a turn is nearly
	// always the after side of the turn before it. A blob is left out of the
	// cascade deliberately — several rows point at one, and there is no
	// reference count for a foreign key to follow, so unreachable content is
	// collected when rows are deleted instead.
	`CREATE TABLE IF NOT EXISTS change_blobs (
		hash    TEXT PRIMARY KEY,
		content BLOB NOT NULL
	);

	CREATE TABLE IF NOT EXISTS changes (
		id            INTEGER PRIMARY KEY,
		session_id    INTEGER NOT NULL REFERENCES chat_sessions(id) ON DELETE CASCADE,
		turn          INTEGER NOT NULL,
		seq           INTEGER NOT NULL,
		path          TEXT NOT NULL,
		before_hash   TEXT NOT NULL DEFAULT '',
		after_hash    TEXT NOT NULL DEFAULT '',
		before_exists INTEGER NOT NULL DEFAULT 0,
		after_exists  INTEGER NOT NULL DEFAULT 0,
		before_mode   INTEGER NOT NULL DEFAULT 0,
		after_mode    INTEGER NOT NULL DEFAULT 0,
		agent         TEXT NOT NULL DEFAULT '',
		origin        INTEGER NOT NULL DEFAULT 0,
		track         INTEGER NOT NULL DEFAULT 0,
		at            TEXT NOT NULL,
		UNIQUE(session_id, turn, path)
	);

	CREATE INDEX IF NOT EXISTS idx_changes_session_turn ON changes(session_id, turn);`,

	// The turn a note was written in, so the turn that spawned a fan-out can
	// say what came back from it. Zero is a note written before any surface
	// said which turn was open — every note already in a store when this
	// column arrived — and it reads as "no turn", not as turn one
	// (docs/capabilities/subagents.md#what-they-share).
	`ALTER TABLE notes ADD COLUMN turn INTEGER NOT NULL DEFAULT 0;`,

	// What a session read: one row per fetch and per search, hanging off the
	// slot's row id so the ledger dies with the conversation it explains.
	// Content-free beyond the URL, the query and the page's own title — the
	// page itself is in the evidence store, and the row names the entry
	// (docs/capabilities/chat.md#what-was-read).
	`CREATE TABLE IF NOT EXISTS sources (
		id            INTEGER PRIMARY KEY,
		session_id    INTEGER NOT NULL REFERENCES chat_sessions(id) ON DELETE CASCADE,
		turn          INTEGER NOT NULL DEFAULT 0,
		agent         TEXT NOT NULL DEFAULT '',
		kind          TEXT NOT NULL,
		query         TEXT NOT NULL DEFAULT '',
		requested_url TEXT NOT NULL DEFAULT '',
		final_url     TEXT NOT NULL DEFAULT '',
		title         TEXT NOT NULL DEFAULT '',
		status        INTEGER NOT NULL DEFAULT 0,
		bytes         INTEGER NOT NULL DEFAULT 0,
		results       INTEGER NOT NULL DEFAULT 0,
		cached        INTEGER NOT NULL DEFAULT 0,
		evidence      TEXT NOT NULL DEFAULT '',
		at            TEXT NOT NULL
	);

	CREATE INDEX IF NOT EXISTS idx_sources_session ON sources(session_id);`,

	// Which user-role messages nobody typed. Older rows default to 0: a
	// conversation stored before this column existed has no record of who
	// wrote what, and reading one as the person's is what it has always
	// looked like on screen.
	`ALTER TABLE chat_messages ADD COLUMN machine INTEGER NOT NULL DEFAULT 0;`,

	// Which backlog item a session was working and which stage of it. A
	// sprint is a tree of sessions — one row for the runner and one for
	// every stage under it — and without these the tree can be walked but
	// not grouped: "what did that item cost" and "which stage burns the
	// rounds" are both a split over the window's sessions, and a split needs
	// a column. Nullable like the settings beside them, because a session that
	// was not a stage of anything is not a stage named ""
	// (docs/capabilities/sessions-and-memory.md#what-a-session-ran-under).
	`ALTER TABLE agent_sessions ADD COLUMN item TEXT;
	ALTER TABLE agent_sessions ADD COLUMN stage TEXT;`,

	// When the store's retention sweeps last ran. They used to run on the
	// first open of every process, which on a machine driving a backlog is
	// several sweeps a minute over tables whose oldest row moves once a day
	// — work nobody asked for, on the connection the command is waiting on
	// (docs/capabilities/sessions-and-memory.md#housekeeping).
	//
	// The stamp is in the store rather than in the process because the
	// processes are the thing there are too many of. One row per job, so a
	// second job with its own cadence is a second row and not a second
	// table.
	`CREATE TABLE IF NOT EXISTS housekeeping (
		job    TEXT NOT NULL PRIMARY KEY,
		ran_at TEXT NOT NULL
	);`,

	// The check-in interval a session ran under, beside the summariser's
	// interval it already carries, so the one number the interruption
	// machinery is tuned by can be compared against itself; and, for a
	// child, how its attempt ended, what the last reading made of its work,
	// how many steers it was given and which attempt the row is. All
	// nullable for the reason the settings columns are: a row written before
	// they existed ran under values nobody recorded, and a default would put
	// every one of them in today's cohort
	// (docs/capabilities/sessions-and-memory.md#a-child-ends-for-a-reason).
	`ALTER TABLE agent_sessions ADD COLUMN check_in_interval INTEGER;
	ALTER TABLE agent_sessions ADD COLUMN end_reason TEXT;
	ALTER TABLE agent_sessions ADD COLUMN verdict TEXT;
	ALTER TABLE agent_sessions ADD COLUMN steers INTEGER;
	ALTER TABLE agent_sessions ADD COLUMN attempt INTEGER;`,

	migrationChildBudget,

	// Where in the session a message was written. The record already places
	// every event at a turn and a round; the conversation placed nothing at
	// all, so "what did round 47 actually search for" was answered by
	// counting rows in one table and hoping they lined up with the other.
	//
	// The position is stored on the message rather than the seq on the
	// event, which is the other way the two tables could have been joined.
	// The message's is both the cheaper write and the only correct one. An
	// event is written the moment a call comes back, and the seq the call's
	// result will end up at is not known then — the conversation is saved
	// later, from a list the resume context has been stripped from — while
	// the turn and the round are in the agent's hand at the instant it
	// appends. And a seq is not a stable name for a message: a compaction
	// rewrites the slot from zero, so every event recorded before it would
	// afterwards point at somebody else's message, silently, in exactly the
	// long sessions the join exists for.
	//
	// Both default to zero, which reads as "no position recorded" — what a
	// message stored before these columns holds, and what a surface that
	// keeps no turn accounting writes
	// (docs/capabilities/sessions-and-memory.md#a-round-can-be-read-back).
	`ALTER TABLE chat_messages ADD COLUMN turn INTEGER NOT NULL DEFAULT 0;
	ALTER TABLE chat_messages ADD COLUMN round INTEGER NOT NULL DEFAULT 0;`,

	// The conversation a session wrote, as a reference. The slot's name was
	// the only link, and a name is not an identity: renaming a saved
	// conversation, or a session being moved to a fresh slot because another
	// process had taken the one it was in, left every row pointing at a name
	// that no longer resolves — and the join that found it was a string
	// match on a formatted timestamp.
	//
	// The name stays beside it. It is what a person types at `shhh chat
	// --resume` and what the export has always carried, so removing it would
	// break a document nobody asked to have changed; the id is what the
	// queries join on.
	//
	// The backfill resolves what the names still match, which is every row
	// whose conversation has not been renamed or pruned since. The rest keep
	// a NULL, because a link that cannot be resolved is not one
	// (docs/capabilities/sessions-and-memory.md#a-round-can-be-read-back).
	//
	// It is ON DELETE SET NULL, which is what chat_sessions.parent_id is and
	// for the same reason: the two tables have separate windows. A
	// conversation is deleted by hand and pruned on its own retention, while
	// the record it explains outlives it — so the delete has to be allowed
	// to happen and leave a row that says the words are gone. Without the
	// clause the reference is enforced immediately (the store opens with
	// foreign_keys on), and one linked session anywhere in a batch fails the
	// whole of PruneOldChats' single DELETE — a prune that quietly does
	// nothing, which is the failure a window cannot survive.
	migrationChatSessionID,

	// Failure handoffs contain durable but non-exportable child context. They
	// live outside agent_sessions so aggregate observability remains content-free.
	`CREATE TABLE IF NOT EXISTS child_handoffs (
		handle TEXT PRIMARY KEY,
		child_session_id INTEGER NOT NULL REFERENCES agent_sessions(id) ON DELETE CASCADE,
		content BLOB NOT NULL,
		created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now'))
	);
	CREATE INDEX IF NOT EXISTS idx_child_handoffs_session ON child_handoffs(child_session_id);`,

	// The fresh-token total the phase columns beside it were split out of.
	// The split is estimates and a remainder, so it does not have to add up,
	// and a report that summed the columns to get the total said a child had
	// overspent a budget it came in under. Nullable like the rest: a row
	// written before this column ran under a total nobody recorded, and a
	// zero would read as a child that took nothing in.
	`ALTER TABLE agent_sessions ADD COLUMN child_tokens_fresh INTEGER;`,

	// An approved plan, kept so a fresh session can be opened holding it. It
	// is a table of its own for the reason child_handoffs is: the content is
	// a person's own words about their own work, and the observability rows
	// beside it stay safe to aggregate and export.
	//
	// The chat slot is a name and not a foreign key, because the record is
	// the thing that outlives the conversation — the whole point of it is a
	// session started after that one is gone, and a cascade would delete the
	// plan with the transcript it was made to replace.
	`CREATE TABLE IF NOT EXISTS plan_records (
		handle TEXT PRIMARY KEY,
		chat_session TEXT NOT NULL DEFAULT '',
		content BLOB NOT NULL,
		created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now'))
	);
	CREATE INDEX IF NOT EXISTS idx_plan_records_session ON plan_records(chat_session);`,

	// Which assistant messages were the public status a long silent run was
	// asked for, so a reopened conversation draws each of them as the note it
	// was rather than promoting it to the answer of a question nobody typed
	// (docs/interface/surfaces.md#the-progress-checkpoint). Older rows
	// default to 0, like the machine column beside them: a conversation
	// stored before this one existed recorded no status notes, and reading
	// its prose as ordinary prose is what it has always looked like.
	`ALTER TABLE chat_messages ADD COLUMN checkpoint INTEGER NOT NULL DEFAULT 0;`,

	// The trust answer holds while the checkout is edited, and an edit is
	// told once instead, naming what moved — which takes a digest per kind
	// rather than the one over everything
	// (docs/capabilities/approvals-and-safety.md#a-checkout-declares-what-it-runs).
	// A row written before this carries none, and that reads as trusted and
	// unchanged: the person answered, and nothing can say what has moved
	// since, so the next session stamps the digests and says nothing.
	`ALTER TABLE project_trust ADD COLUMN kinds TEXT NOT NULL DEFAULT '';`,

	// The name the supervisor knows a child by — a role and a counter, never
	// the task — so a fan-out's rows read back as the agents the map drew
	// rather than as three rows of the same role told apart only by row id.
	// Nullable, and NULL on every row that is not a child's: a session, a
	// headless run and a one-shot have no name to carry, and a row written
	// before this column existed is a child nobody wrote a name down for.
	`ALTER TABLE agent_sessions ADD COLUMN name TEXT;`,

	// The checkout a conversation was last written down in, beside the
	// commit that save recorded, so a listing of the sessions running on
	// this machine can say where each one is standing
	// (docs/capabilities/sessions-and-memory.md#a-session-knows-it-is-not-alone).
	// It is the slot's and not the record's: agent_sessions stores no paths,
	// and a slot is already a conversation — content by definition. Empty on
	// every slot written before it, which is a listing saying it does not
	// know rather than guessing.
	`ALTER TABLE chat_sessions ADD COLUMN root TEXT NOT NULL DEFAULT '';`,

	// Which machine message a user-role row is, where a rebuilt transcript
	// has to tell one from another: the progress request drew no row live,
	// and a mark is what says so whatever words it was sent in
	// (docs/interface/surfaces.md#the-progress-checkpoint). Nullable, and
	// NULL on every other message and on every row written before it, which
	// reads as unmarked.
	`ALTER TABLE chat_messages ADD COLUMN machine_kind TEXT;`,

	// The child-budget columns again, for the stores that recorded them
	// without adding them. That step was inserted at position 30 rather than
	// appended, so a store already past 29 took it as done and ran what
	// followed, and every query over agent_sessions then failed on
	// child_budget. This one runs through addMissingColumns, which adds only
	// the columns a store lacks — none on a store that ran step 30, all
	// seven on one that did not — so both end at the same schema.
	migrationChildBudget,

	// Whether a writer's commands had to run contained, beside the profile
	// they ran under, so a comparison can split on the one setting that
	// decides whether a writer on a host with no mechanism runs anything at
	// all. Nullable for the reason the other settings columns are.
	`ALTER TABLE agent_sessions ADD COLUMN agents_require_sandbox INTEGER;`,

	// The session's own working checklist, beside the compaction summary, so
	// a conversation opened again shows the steps it was on rather than
	// losing them to the reopening (docs/capabilities/coding-agent.md#the-session-keeps-its-own-working-steps).
	// It is the slot's, like the summary: a conversation's own words. Empty
	// on every slot written before it, which is a session with no list.
	`ALTER TABLE chat_sessions ADD COLUMN steps TEXT NOT NULL DEFAULT '';`,

	// What each command the model ran was for, as a word from a closed set
	// and never the command
	// (docs/capabilities/sessions-and-memory.md#a-command-is-recorded-by-what-it-was-for).
	// Empty on every row written before it, which the dashboard counts as
	// unrecorded rather than as other.
	`ALTER TABLE agent_events ADD COLUMN purpose TEXT NOT NULL DEFAULT '';`,

	// A quality check that failed and then passed on its rerun, counted per
	// checkout, with the exit code the failing run gave. The count lives here
	// rather than in the checkout for the reason the offers above do, and
	// one more: it is a reading of how this machine ran the checks, not a
	// fact about the code, so a file in the checkout would travel with a
	// clone to a machine that never flaked — and writing it would move the
	// very tree the gate fingerprints, making every flaked run stale
	// (docs/capabilities/testing.md#a-flake-is-counted-where-it-happened).
	`CREATE TABLE IF NOT EXISTS gate_flakes (
		root         TEXT NOT NULL,
		suite        TEXT NOT NULL,
		"check"      TEXT NOT NULL,
		command      TEXT NOT NULL,
		seen         INTEGER NOT NULL,
		first_exit   INTEGER NOT NULL,
		first_at     TEXT NOT NULL,
		last_at      TEXT NOT NULL,
		last_session TEXT NOT NULL DEFAULT '',
		PRIMARY KEY (root, suite, "check")
	);`,

	// Where a turn's time went and how long a session took to start
	// (docs/capabilities/sessions-and-memory.md#startup-and-waits-are-timed).
	// The four waits ride the turn row they split, so a reader adds four
	// columns to get the duration beside them rather than joining rows; the
	// count is the stream events a quiet stretch's row says arrived and drew
	// nothing. A startup phase and a quiet stretch are rows of kinds of their
	// own in the columns already here. Nullable, and NULL on every row
	// written before them and on a surface that does not split its turns,
	// which reads as unrecorded rather than as a turn that waited on nothing.
	// One column a step, so a step replayed against a store that already has
	// its column is skipped rather than refused (skipAddedColumn).
	`ALTER TABLE agent_events ADD COLUMN model_first_ms INTEGER;`,
	`ALTER TABLE agent_events ADD COLUMN model_stream_ms INTEGER;`,
	`ALTER TABLE agent_events ADD COLUMN tool_ms INTEGER;`,
	`ALTER TABLE agent_events ADD COLUMN person_ms INTEGER;`,
	`ALTER TABLE agent_events ADD COLUMN delivered INTEGER;`,

	// A proposal the person declined — a memory, and whatever else is offered
	// on a card — keyed on the checkout, the kind and the hash of its
	// normalised text, so it is not raised again in any later session
	// (docs/capabilities/sessions-and-memory.md#memory-is-what-shhh-knows-about-your-project).
	// The row lives here rather than in the checkout because a no is one
	// person's answer and not a fact about the code: a file in the checkout
	// would travel with a clone to a colleague who never said it, and writing
	// one would leave the tree dirty for an answer that changed nothing in it.
	// The text is kept beside the hash so the list can say what was declined.
	`CREATE TABLE IF NOT EXISTS proposals_declined (
		id          INTEGER PRIMARY KEY,
		root        TEXT NOT NULL,
		kind        TEXT NOT NULL,
		hash        TEXT NOT NULL,
		text        TEXT NOT NULL DEFAULT '',
		declined_at TEXT NOT NULL,
		UNIQUE (root, kind, hash)
	);`,

	// How auto mode's classifier was asked, beside the model it asked, so a
	// comparison can set sessions on one backend against sessions on the
	// other (docs/capabilities/sessions-and-memory.md#what-a-session-ran-under).
	// Nullable for the reason the other settings columns are.
	`ALTER TABLE agent_sessions ADD COLUMN classifier_backend TEXT;`,

	// The handoff a person left on a conversation for its next sitting
	// (docs/capabilities/sessions-and-memory.md#a-session-can-leave-a-handoff).
	// A column of its own rather than a field of the resume columns: those
	// are rewritten on every save, and this is written only when the person
	// says yes to one.
	`ALTER TABLE chat_sessions ADD COLUMN handoff TEXT NOT NULL DEFAULT '';`,

	// What a tool result carried beside its text (provider.Message.Value):
	// the quality gate's reading of its own verdict, kept so a reopened
	// session draws the gate's row from the value and not from a parse of
	// the text. NULL is every result that carried none, and one stored
	// before the column was.
	`ALTER TABLE chat_messages ADD COLUMN value TEXT;`,

	// What each endpoint's responses have said about its prompt cache
	// (docs/capabilities/providers.md#the-session-says-whether-the-cache-worked),
	// kept across sessions so it can be read with none open. Keyed where the
	// cache lives: the provider, the endpoint inside it, the model and the
	// lease, which on the Messages API makes two caches of one model. The
	// lifetime bounds are measured from idle gaps the sessions already had,
	// and zero is a bound nothing has measured yet. reports is the set of
	// cache field names the endpoint has sent, comma-separated.
	`CREATE TABLE IF NOT EXISTS cache_readings (
		provider      TEXT NOT NULL,
		endpoint      TEXT NOT NULL,
		model         TEXT NOT NULL,
		lease         TEXT NOT NULL,
		requests      INTEGER NOT NULL DEFAULT 0,
		with_reads    INTEGER NOT NULL DEFAULT 0,
		with_writes   INTEGER NOT NULL DEFAULT 0,
		last_at       TEXT NOT NULL DEFAULT '',
		last_pct      INTEGER NOT NULL DEFAULT 0,
		confirmed     TEXT NOT NULL DEFAULT '',
		survived_max_s INTEGER NOT NULL DEFAULT 0,
		survived_n    INTEGER NOT NULL DEFAULT 0,
		expired_min_s INTEGER NOT NULL DEFAULT 0,
		expired_n     INTEGER NOT NULL DEFAULT 0,
		reports       TEXT NOT NULL DEFAULT '',
		updated_at    TEXT NOT NULL,
		PRIMARY KEY (provider, endpoint, model, lease)
	);`,

	// Whether the slot's standing account owes a reading: a quit does not
	// wait on a model request, so it saves the account it has and marks the
	// slot, and the next opening takes the reading
	// (docs/capabilities/sessions-and-memory.md#a-title-you-did-not-write).
	`ALTER TABLE chat_sessions ADD COLUMN account_owed INTEGER NOT NULL DEFAULT 0;`,

	// What the session's classifier spent, from the ledger's classifier
	// origin, so a report can price a verdict by the backend that reached it.
	`ALTER TABLE agent_sessions ADD COLUMN classifier_cost REAL NOT NULL DEFAULT 0;`,

	// What trust accepted, kept: a copy of each covered file as the person
	// accepted it, beside the digest, so a change can be shown against what
	// was agreed to and not only counted
	// (docs/capabilities/approvals-and-safety.md#a-change-waits-for-you-to-accept-it).
	// Content is NULL where none was kept (a link, a file past the caps), and
	// the row still says the file was there. Each row carries the fingerprint
	// of the record it was written with, and counts only while the record
	// still has it: a build that does not know the table can move the record. The decline row is the person's
	// "carry on without" for one fingerprint. Both tables are new and nothing
	// existing is altered, so a build that predates them opens this store,
	// ignores them and keeps working for everything it knew: a store is only
	// ever moved forward, and an older build is not made to understand it.
	`CREATE TABLE IF NOT EXISTS project_trust_files (
		root        TEXT NOT NULL,
		path        TEXT NOT NULL,
		fingerprint TEXT NOT NULL,
		digest      TEXT NOT NULL,
		content     BLOB,
		PRIMARY KEY (root, path)
	);
	CREATE TABLE IF NOT EXISTS project_trust_declined (
		root        TEXT NOT NULL PRIMARY KEY,
		fingerprint TEXT NOT NULL,
		declined_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now'))
	);`,

	// What a request was billed. A model can charge more for a request whose
	// prompt is long, and only the session that made the requests knows which
	// ones were, so the figure is written with the tokens rather than worked
	// out from their totals afterwards. NULL is a row recorded before this
	// column, or one the pricing table had no price for: it is never read as
	// free, and a row from before is not re-costed when it is read back.
	`ALTER TABLE requests ADD COLUMN est_cost REAL;`,

	// Whether a run said its machine is disposable, beside the other settings
	// it ran under, so a comparison can split on the one setting that changes
	// which refusals an unattended run meets
	// (docs/capabilities/headless.md#a-throwaway-machine-can-be-said-so).
	// Nullable for the reason the other settings columns are.
	`ALTER TABLE agent_sessions ADD COLUMN disposable INTEGER;`,
}

const (
	// chatSessionIDMigration is one-indexed because schema_version records
	// migration numbers, not slice offsets.
	chatSessionIDMigration = 32

	// childBudgetRepairMigration is migration 30 appended again, run only
	// for the columns a store does not already have.
	childBudgetRepairMigration = 41

	// migrationChildBudget is migration 30 and, repeated, migration 41: the
	// columns a child's end is budgeted and attributed by. Nullable for the
	// reason the settings columns are — a row written before they existed
	// ran under a budget nobody recorded.
	migrationChildBudget = `ALTER TABLE agent_sessions ADD COLUMN child_budget INTEGER;
	ALTER TABLE agent_sessions ADD COLUMN child_admission_floor INTEGER;
	ALTER TABLE agent_sessions ADD COLUMN child_tokens_inherited INTEGER;
	ALTER TABLE agent_sessions ADD COLUMN child_tokens_setup INTEGER;
	ALTER TABLE agent_sessions ADD COLUMN child_tokens_tools INTEGER;
	ALTER TABLE agent_sessions ADD COLUMN child_tokens_analysis INTEGER;
	ALTER TABLE agent_sessions ADD COLUMN child_tokens_handoff INTEGER;`

	migrationChatSessionID = `ALTER TABLE agent_sessions ADD COLUMN chat_session_id INTEGER REFERENCES chat_sessions(id) ON DELETE SET NULL;
	UPDATE agent_sessions SET chat_session_id =
		(SELECT c.id FROM chat_sessions c WHERE c.name = agent_sessions.chat_session)
	 WHERE chat_session != '';`

	migrationChatSessionIDBackfill = `UPDATE agent_sessions SET chat_session_id =
		(SELECT c.id FROM chat_sessions c WHERE c.name = agent_sessions.chat_session)
	 WHERE chat_session != '';`
)

// migrate brings the store up to the current schema, one step per
// transaction. Every step is applied under BEGIN IMMEDIATE with the version
// re-read inside the lock, because two connections can open the same store
// at once — the root command's background history purge and the command's
// own open — and a version read outside the lock lets both apply the same
// ALTER TABLE, which fails the second with a duplicate column. The busy
// timeout makes the loser wait rather than fail, and the re-read makes it
// find the step already recorded and move on.
//
// The version table itself is created under the same lock. As a bare
// statement it starts a read transaction to look the table up and only then
// asks to write, and in WAL mode a writer whose snapshot has gone stale is
// refused outright (SQLITE_BUSY_SNAPSHOT) rather than made to wait — so two
// openers of a brand-new store could race, and the busy timeout never got a
// say. BEGIN IMMEDIATE takes the write lock before reading anything, and
// that wait is the one the timeout covers.
func (db *DB) migrate() error {
	ctx := context.Background()
	// One conn for the whole run: BEGIN IMMEDIATE is a statement rather than
	// a database/sql option, and it has to run on the same connection the
	// step and its COMMIT do.
	conn, err := db.sql.Conn(ctx)
	if err != nil {
		return fmt.Errorf("migrate: %w", err)
	}
	defer conn.Close()

	if _, err := conn.ExecContext(ctx, `BEGIN IMMEDIATE`); err != nil {
		return fmt.Errorf("begin migration: %w", err)
	}
	if _, err := conn.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_version (version INTEGER NOT NULL)`); err != nil {
		_, _ = conn.ExecContext(ctx, `ROLLBACK`)
		return fmt.Errorf("create schema_version: %w", err)
	}
	if _, err := conn.ExecContext(ctx, `COMMIT`); err != nil {
		return fmt.Errorf("create schema_version: %w", err)
	}

	for {
		if _, err := conn.ExecContext(ctx, `BEGIN IMMEDIATE`); err != nil {
			return fmt.Errorf("begin migration: %w", err)
		}
		var current int
		if err := conn.QueryRowContext(ctx, `SELECT COALESCE(MAX(version), 0) FROM schema_version`).Scan(&current); err != nil {
			_, _ = conn.ExecContext(ctx, `ROLLBACK`)
			return fmt.Errorf("read schema version: %w", err)
		}
		if current >= len(migrations) {
			_, _ = conn.ExecContext(ctx, `ROLLBACK`)
			return nil
		}
		statement, err := migrationStatement(ctx, conn, current)
		if err != nil {
			_, _ = conn.ExecContext(ctx, `ROLLBACK`)
			return fmt.Errorf("prepare migration %d: %w", current+1, err)
		}
		if _, err := conn.ExecContext(ctx, statement); err != nil {
			_, _ = conn.ExecContext(ctx, `ROLLBACK`)
			return fmt.Errorf("migration %d: %w", current+1, err)
		}
		if _, err := conn.ExecContext(ctx, `INSERT INTO schema_version (version) VALUES (?)`, current+1); err != nil {
			_, _ = conn.ExecContext(ctx, `ROLLBACK`)
			return fmt.Errorf("record migration %d: %w", current+1, err)
		}
		if _, err := conn.ExecContext(ctx, `COMMIT`); err != nil {
			return fmt.Errorf("commit migration %d: %w", current+1, err)
		}
	}
}

// Versions reports the step count the store records and the most this build
// holds, so a row can say the store is newer than the build. A newer store
// still opens; see docs/capabilities/sessions-and-memory.md#an-older-build-opens-a-newer-store.
func (db *DB) Versions() (recorded, known int, err error) {
	err = db.sql.QueryRow(`SELECT COALESCE(MAX(version), 0) FROM schema_version`).Scan(&recorded)
	return recorded, len(migrations), err
}

// migrationStatement repairs the two released faults in the list. Migration
// 32 was once partially applied: it added the column but did not record the
// migration, and trying the ALTER again leaves that store unable to open, so
// its safe backfill runs and the step is recorded instead. Migration 41 is
// migration 30 appended again for the stores that recorded 30 without
// running it, and adds only the columns a store is missing.
func migrationStatement(ctx context.Context, conn *sql.Conn, current int) (string, error) {
	if current+1 == childBudgetRepairMigration {
		return addMissingColumns(ctx, conn, migrations[current])
	}
	if current+1 != chatSessionIDMigration {
		return skipAddedColumn(ctx, conn, migrations[current])
	}
	var present bool
	if err := conn.QueryRowContext(ctx, `SELECT EXISTS (
		SELECT 1 FROM pragma_table_info('agent_sessions') WHERE name = 'chat_session_id'
	)`).Scan(&present); err != nil {
		return "", fmt.Errorf("check chat session reference: %w", err)
	}
	if present {
		return migrationChatSessionIDBackfill, nil
	}
	return migrations[current], nil
}

// addColumnStep matches a migration that is one `ALTER TABLE t ADD COLUMN c`
// and nothing else, capturing the table and the column.
var addColumnStep = regexp.MustCompile(
	`(?is)\AALTER\s+TABLE\s+([A-Za-z_][A-Za-z0-9_]*)\s+ADD\s+COLUMN\s+([A-Za-z_][A-Za-z0-9_]*)\b[^;]*;?\s*\z`)

// skipAddedColumn turns a single ADD COLUMN step into a no-op when the column
// is already there. Every step from the repaired one onwards can be replayed
// against a store that already has its effect — the repair rewinds the
// recorded version, not the schema — and SQLite has no `ADD COLUMN IF NOT
// EXISTS`, so a bare ALTER fails with "duplicate column name" and the store
// cannot be opened at all. Only the single-statement form is recognised: a
// step that does several things is not made half-idempotent behind the
// author's back.
func skipAddedColumn(ctx context.Context, conn *sql.Conn, statement string) (string, error) {
	m := addColumnStep.FindStringSubmatch(strings.TrimSpace(statement))
	if m == nil {
		return statement, nil
	}
	var present bool
	if err := conn.QueryRowContext(ctx,
		`SELECT EXISTS (SELECT 1 FROM pragma_table_info(?) WHERE name = ?)`, m[1], m[2]).Scan(&present); err != nil {
		return "", fmt.Errorf("check column %s.%s: %w", m[1], m[2], err)
	}
	if present {
		return `SELECT 1`, nil
	}
	return statement, nil
}

// addMissingColumns keeps each ADD COLUMN of a step made only of them and
// drops the ones whose column the table already has, since SQLite has no
// `ADD COLUMN IF NOT EXISTS`. Unlike skipAddedColumn it takes several
// statements, which is safe only because each is a column and nothing else;
// a step carrying anything else is refused rather than run half-checked.
func addMissingColumns(ctx context.Context, conn *sql.Conn, statement string) (string, error) {
	var keep []string
	for _, part := range strings.Split(statement, ";") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		m := addColumnStep.FindStringSubmatch(part)
		if m == nil {
			return "", fmt.Errorf("not a single ADD COLUMN: %q", part)
		}
		var present bool
		if err := conn.QueryRowContext(ctx,
			`SELECT EXISTS (SELECT 1 FROM pragma_table_info(?) WHERE name = ?)`, m[1], m[2]).Scan(&present); err != nil {
			return "", fmt.Errorf("check column %s.%s: %w", m[1], m[2], err)
		}
		if !present {
			keep = append(keep, part+";")
		}
	}
	if len(keep) == 0 {
		return `SELECT 1`, nil
	}
	return strings.Join(keep, "\n"), nil
}

// openRetries bounds how many times a fresh opener tries the migration again
// after SQLite refused its lock outright, and openRetryWait is the pause
// between tries — together about a second, which is longer than any first
// migration step takes.
const (
	openRetries   = 20
	openRetryWait = 50 * time.Millisecond
)

// migrateWithRetry is migrate, tried again when SQLite refused a lock rather
// than waiting for it. The busy timeout covers a wait, but there is one
// SQLite will not make: two openers of a brand-new store, one holding a
// shared lock while it switches the journal mode and the other holding a
// reserved lock while it commits the first step, would each be waiting on
// the other, so the switcher is handed SQLITE_BUSY at once instead of the
// busy handler (sqlite.org/c3ref/busy_handler.html). Nothing is half-done on
// that connection — the pragma is the first thing it ran — so it starts over,
// and the second time the store is already in WAL and the wait is one the
// timeout covers. It showed up as a one-in-hundreds failure of the concurrent
// opener test on the CI runner and never on a workstation.
func (db *DB) migrateWithRetry() error {
	var err error
	for attempt := 0; attempt <= openRetries; attempt++ {
		if err = db.migrate(); err == nil || !refusedLock(err) {
			return err
		}
		time.Sleep(openRetryWait)
	}
	return err
}

// refusedLock reports whether err is SQLITE_BUSY: a lock SQLite handed back
// rather than waited for. A busy timeout that ran out arrives as the same
// code, and after the retries the difference no longer matters.
//
// Only the primary result code is compared, and that is what the mask is for.
// The driver turns extended result codes on, so the refusal a write gets on
// its way up from a read of a snapshot another connection has since written
// past arrives as SQLITE_BUSY_SNAPSHOT — 517, the same primary code with a
// second byte saying which busy it was (sqlite.org/rescode.html#busy_snapshot).
// It is the refusal the steady-state retry exists for, and an equality test
// on 5 alone let two thirds of them through.
func refusedLock(err error) bool {
	var e *sqlite.Error
	return errors.As(err, &e) && e.Code()&0xff == sqlite3.SQLITE_BUSY
}
