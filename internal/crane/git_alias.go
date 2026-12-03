package crane

// git_alias.go keeps the names the views and tests already bind while
// the backend implementation lives in internal/crane/git.

import (
	"github.com/antgroup/hugescm/internal/crane/git"
)

// The backend contract and its row shapes.
type (
	repoBackend   = git.RepoBackend
	fileEntry     = git.FileEntry
	commitRow     = git.CommitRow
	commitQuery   = git.CommitQuery
	commitFile    = git.CommitFile
	stashRow      = git.StashRow
	branchTip     = git.BranchTip
	stashFileDiff = git.StashFileDiff
	treeEntry     = git.TreeEntry
)

// Reader and probe limits shared with the views.
const (
	maxReaderBytes = git.MaxReaderBytes
	maxHexBytes    = git.MaxHexBytes
)

// The backend constructors the app wires.
func openBackend(dir string) (repoBackend, error) { return git.OpenBackend(dir) }

func openZetaBackend(dir string) (*git.ZetaBackend, error) { return git.OpenZetaBackend(dir) }

func openGitBackend(dir string) (*git.GitBackend, error) { return git.OpenGitBackend(dir) }

// Helpers the loaders and views share with the backend package.
func errorsIsUnborn(err error) bool    { return git.ErrorsIsUnborn(err) }
func pathIsBinary(content []byte) bool { return git.PathIsBinary(content) }
func repoPathEscapes(path string) bool { return git.RepoPathEscapes(path) }

// The save baseline and its conflict sentinel.
func fileStamp(content []byte) string { return git.Stamp(content) }

const missingStamp = git.MissingStamp

var errFileChanged = git.ErrFileChanged

func parseStashPatch(text string) ([]*stashFileDiff, int, int, error) {
	return git.ParseStashPatch(text)
}

// The doctor's report shapes and vocabulary.
type (
	doctorStatus     = git.DoctorStatus
	doctorCheckID    = git.DoctorCheckID
	doctorActionKind = git.DoctorActionKind
	doctorAction     = git.DoctorAction
	doctorVerbEnv    = git.DoctorVerbEnv
	doctorFinding    = git.DoctorFinding
	doctorCheck      = git.DoctorCheck
	doctorSummary    = git.DoctorSummary
	doctorMapFile    = git.DoctorMapFile
	doctorMapNode    = git.DoctorMapNode
	doctorReport     = git.DoctorReport
)

const (
	doctorOK   = git.DoctorOK
	doctorWarn = git.DoctorWarn
	doctorInfo = git.DoctorInfo

	doctorLargeBlobs = git.DoctorLargeBlobs
	doctorBloat      = git.DoctorBloat
	doctorResidue    = git.DoctorResidue
	doctorIgnoreDirs = git.DoctorIgnoreDirs
	doctorIdent      = git.DoctorIdent
	doctorRemote     = git.DoctorRemote
	doctorLFS        = git.DoctorLFS

	doctorActionGC     = git.DoctorActionGC
	doctorActionIgnore = git.DoctorActionIgnore
	doctorActionAbort  = git.DoctorActionAbort
	doctorActionFetch  = git.DoctorActionFetch

	doctorMapFoldName   = git.DoctorMapFoldName
	doctorMapLimitBytes = git.DoctorMapLimitBytes
)
