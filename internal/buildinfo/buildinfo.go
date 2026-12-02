// Package buildinfo holds the version and commit of the build. The release sets them with
// -ldflags "-X github.com/d0whc3r/agent-brain/internal/buildinfo.Version=1.2.3 -X ...Commit=SHA".
package buildinfo

var (
	Version = "dev"
	Commit  = "unknown"
)

// Short returns the first 12 characters of Commit.
func Short() string {
	if len(Commit) > 12 {
		return Commit[:12]
	}
	return Commit
}
