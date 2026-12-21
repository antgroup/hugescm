// Package settings renders the settings window: the title band, the
// section rail, the five panes, the shared controls and the profile and
// key editors. The app owns the config, the setters and the confirm
// dialogs; this package receives a per-frame snapshot and verbs through
// Chrome and Host and never holds the app.
package settings
