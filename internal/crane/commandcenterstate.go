package crane

// commandcenterstate.go groups the Command Center walk's state and its
// stop generation. The workspaceTab embeds it so commandcenter.go keeps
// its short field names.

// commandCenterState is one tab's file walk.
type commandCenterState struct {
	ccFiles []string
	ccDone  bool
	ccBusy  bool
	ccGen   int
}
