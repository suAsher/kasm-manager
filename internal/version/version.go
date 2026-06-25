package version

var (
	Version = "dev"
	Commit  = "unknown"
)

type BuildInfo struct {
	Version string `json:"version"`
	Commit  string `json:"commit"`
}

func Info() BuildInfo {
	return BuildInfo{
		Version: Version,
		Commit:  Commit,
	}
}
