package docker

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"time"
)

type Draft struct {
	Kind     string
	Resource Resource
	Values   map[string]string
	Endpoint string
}

type Operation struct {
	Draft                              Draft
	Args                               []string
	Preview                            []string
	Budget                             time.Duration
	ReadOnly, Interactive, Destructive bool
	ConfirmName                        string
	Sources                            []sourceGuard
	Guards                             []identityGuard
	seal                               [32]byte
	Project                            *ComposeProject
	RegistryState                      string
	ServerProof                        json.RawMessage // transient ordered metadata, sealed for server Attach
	createParent                       os.FileInfo
}

type sourceGuard struct{ Path, Digest string }

type OperationBackend interface {
	Prepare(context.Context, Draft) (Operation, error)
	Execute(context.Context, Operation) (string, error)
	Interactive(context.Context, Operation) (*exec.Cmd, error)
}

// InteractiveExecSession owns an attached container terminal until Close.
type InteractiveExecSession interface {
	io.ReadWriteCloser
	Resize(context.Context, uint, uint) error
}

func CloneDraft(d Draft) Draft {
	if d.Resource.Project != nil {
		p := *d.Resource.Project
		p.Files = append([]string{}, p.Files...)
		d.Resource.Project = &p
	}
	v := map[string]string{}
	for k, s := range d.Values {
		v[k] = s
	}
	d.Values = v
	return d
}
