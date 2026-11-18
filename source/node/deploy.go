package main

// DeployLink is an extra package listed under Deployment > Deploy On.
type DeployLink struct {
	Name string `json:"name"`
	Path string `json:"path"` // a file or folder of the update repository, or a full URL
	OS   string `json:"os,omitempty"`
}
