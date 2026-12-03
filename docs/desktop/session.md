# Session restore

How Crane remembers a workspace across launches: what is saved, when it
is restored, and what is deliberately never persisted.

## 1. Goals

- Reopen the last repository with the same view (Changes / Files /
  History / Graph / Stashes / Doctor), sidebar width, terminal panel
  state and open file tabs.
- Restore the tree's open directories, each list's scroll position and
  the active editor's caret and vertical scroll.
- Restore unsaved code and Files-reader buffers as dirty tabs after a
  crash, with the disk baseline they were edited from.
- Restore silently. A missing repository or file never blocks startup
  with a dialog.
- Keep the file local, small and crash-safe.

## 2. Non-goals

- Unsaved editor buffers ride the session as drafts and come back as
  dirty tabs after a crash (hot exit). See §5 and §8 P3.
- Terminal processes, scrollback and working directories. See §8 P2.
- Transient UI: dialogs, confirms, branch/repository pickers, the
  Command Center, search overlays, notifications, in-flight Doctor
  sweeps, hover and pointer state.
- Window geometry. mygo's `WindowOptions.StateKey` already restores
  position, size, maximized and full-screen through
  `window-state.json`, including off-screen clamping.
- Multiple repositories per window. The window currently holds one
  workspace tab; the `tabs` array stays in the schema for a future
  multi-repo tab bar, and only the first record is restored.

## 3. Layers

| Layer | Lifetime | Examples |
|---|---|---|
| Window | per window, mygo | position, size, maximized |
| Workspace | per repository | view, sidebar width, open dirs, list scroll, open file tabs, caret/scroll, commit draft, selections, unsaved drafts |
| Process | never persisted | dialogs, overlays, terminal processes, Doctor sweeps |

The workspace layer is keyed by the repository path inside the current
session file. A future P2 moves it to a `workspaces` map keyed by the
canonicalized path so switching back to a repository restores its own
state even after it left the window.

## 4. Storage

- Path: `<user-data>/session.json` (`mygo.App.Path(PathUserData)`).
- Format: indented JSON, schema `version` integer, unknown fields
  ignored, forward-incompatible versions still parse known fields.
- Mode: `0600`; repository paths are private. The temp file is chmodded
  before the atomic rename.
- Write: 500 ms debounce after a semantic change, plus a synchronous
  flush on quit; temp file + `rename`. Never on every frame.
- Corrupt file: rename to `session.json.bak` and start from an empty
  session. A read error other than malformed JSON is not corruption and
  keeps the file.
- Bounds: `MaxTabs=32`, `MaxOpenFiles=24`, `TopRepos=20`, sidebar
  `240..360`, scroll offsets `>= 0`, open-dir lists capped and sorted,
  drafts `MaxDraftBytes=2 MiB` each and `MaxDraftTotal=8 MiB` per file.

## 5. Schema

P1 fields are marked; the rest is the target shape.

```jsonc
{
  "version": 1,

  "active": 0,
  "recentRepos": ["/Users/me/dev/crane"],

  "termTabs": 1, "termTab": 0, "termOpen": true, "termH": 260,
  "termCollapsed": false, "termZoomed": false, "sideCollapsed": false,

  "tabs": [{
    "path": "/Users/me/dev/crane",
    "view": "changes",
    "sidebarW": 280,
    "commitDraft": "",

    // selections (existing)
    "selFile": "cmd/crane/main.go",
    "selStaged": "", "selCommit": "3ae6b9e…", "selStash": "stash@{0}",
    "diffStaged": false, "filesSel": "cmd/crane",
    // the reader's inline line blame toggle
    "blame": true,
    // the Files reader's unsaved buffer (nil when clean)
    "filesDraft": "…", "filesDraftBase": "sha256…",

    // P1: expanded trees
    "changesOpen": ["cmd", "cmd/crane"],
    "filesOpen": ["cmd", "cmd/crane", "docs"],

    // P1: list scroll, DIPs
    "changesScroll": 0, "filesScroll": 120,
    "historyScroll": 0, "graphScroll": 0, "stashesScroll": 0,

    // open file tabs; P1 adds the caret/scroll of the active reader.
    // draft is the unsaved text a crash left; draftBase is the disk
    // stamp it was edited from.
    "openFiles": [
      {"kind": "code", "path": "cmd/crane/main.go",
       "cursorLine": 42, "cursorCol": 8, "scrollY": 320,
       "draft": "…", "draftBase": "sha256…"}
    ],
    "activeFile": 0
  }]
}
```

Only the *active* reader has live editor state; `cursorLine`,
`cursorCol` and `scrollY` are therefore written on at most one entry per
record (the file `readerListKey` names). Other open tabs restore as
tabs, not as caret positions.

`draft` is present only for a dirty `code` tab; `filesDraft` is the
Files reader's buffer keyed by `filesSel`. A draft whose text equals the
disk copy is dropped. Drafts are written 500 ms after the last edit
(the session debounce), so a crash inside that window loses the last
keystrokes. Quitting normally with Save or Discard leaves no draft; a
Discard marks the buffers clean before the final session write.

`kind` remains `code`, `diff` or `preview`. `rev` is retired and dropped
on load.

## 6. Restore sequence

1. Parse and clamp. Any malformed JSON moves the file to `.bak`; a
   valid-but-old shape is clamped into the current bounds.
2. Open the repository. An explicit CLI path wins and the session does
   not replace it (`loadSessionFor(explicit)`).
3. Apply the workspace record: view, sidebar, draft, selections,
   expanded directories and the open file tab set.
4. Draw immediately. Lists may still be loading.
5. When a list's data lands, apply its saved scroll **once**. Guard
   with `restorePending`: a zero-height first frame must not clamp the
   saved offset to 0 and forget it.
6. When a reader document first creates its `editor.State`, apply the
   saved caret (`GoTo`, which clamps out-of-range lines/columns) and
   then `SetScrollY`. Consume the pending value; never re-apply it on a
   later rebuild of the same file.
7. Missing repositories, files and directories are dropped silently.
   An invalid active view falls back to Changes; an invalid active file
   falls back to the nearest tab or no tab. The window shows its normal
   empty/loading state, never a modal.

## 7. Failure policy

| Failure | Behavior |
|---|---|
| `session.json` unreadable | keep it; start empty |
| malformed JSON | rename `.bak`; start empty |
| repository gone | drop the record; welcome state |
| open file gone | drop the tab (a dirty draft keeps it, so a save can recreate the file) |
| open directory gone | drop the entry |
| caret past the file's end | clamp (editor's `offsetOf` already does) |
| saved view unknown | fall back to Changes |
| write fails | keep the previous file; retry on the next tick/quit |

## 8. Phases

### P1 — this change

- `version`, `0600`, malformed-JSON `.bak`.
- Expanded directories for Changes and Files.
- Scroll restore for Changes, Files, History, Graph and Stashes.
- Active reader caret and vertical scroll.
- Tests: round trip, clamping, corrupt file, one-shot scroll after a
  late load, caret restore after the reader doc lands.

### P2

- Per-repository workspace map so a repository that left the window
  restores its open files and layout when reopened.
- Terminal tabs: working directory (shell integration / OSC 7 on Unix)
  and scrollback optionally.
- Exact horizontal scroll and diff-side scroll.

### P3 — hot exit (landed)

- Dirty `code` tabs and the Files reader's buffer ride the session as
  `draft`/`filesDraft`; no separate backup tree.
- Restore is silent: the buffers come back with dirty dots and the disk
  baseline they were edited from. A save then uses the existing
  file-changed-on-disk conflict if the disk moved while Crane was away.
- `draftBase` is the save baseline; a missing baseline falls back to the
  freshly read disk stamp. A restored draft tab reads as dirty before its
  editor is built, so closing it asks and Save-all writes its text.
- External read-only tabs (standard library/module cache) persist with an
  `external` flag and their absolute path; a missing external file drops
  its tab like a repository file.
- Drafts are bounded per buffer and per file; an oversized buffer is
  left out (the disk copy is still there).
- Clean Save/Discard clears the drafts; a crash preserves the last
  debounced write.

## 9. Acceptance

- Quit with two files open, a scrolled History, folded Changes folders
  and an editor caret in the middle of a file; relaunch: same view,
  same open tabs, same expanded folders, same scroll, same caret.
- Kill the process with a dirty code tab and a dirty Files reader;
  relaunch: both come back dirty with their text; saving either writes
  the buffer, discarding leaves the disk copy.
- Delete one of the open files between launches: the tab disappears,
  everything else restores, no dialog; a dirty draft for a deleted file
  still restores and a save recreates it.
- Corrupt `session.json`: Crane starts clean, writes a `.bak`, and the
  next session saves normally.
- `session.json` is mode `0600`; any buffer text it carries is bounded
  by `MaxDraftBytes`/`MaxDraftTotal`.