// Package doctor renders the repository doctor view: the bubble map
// stage, the findings panel and the heartbeat ring. The app owns the
// report, the verbs and the per-tab caches; this package receives them
// through Chrome and Host and never holds the app or a workspace tab.
package doctor
