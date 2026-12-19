package docker

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"dockdock/internal/safetext"
)

// Connection is display-only metadata plus an opaque captured definition identity.
// Address never contains passwords, query parameters or fragments.
type Connection struct {
	Name, Kind, Address, Identity, Disabled string
	Current                                 bool
}
type SSHConnection struct{ Name, Host, User, Port string }

// New context names deliberately use a portable subset: 1–63 ASCII letters,
// digits, underscores, dots or hyphens, starting with a letter or digit.
var connectionName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,62}$`)

// Existing Docker context names are not container/resource names. In
// particular, Docker accepts '+'. Keep option, control and size guards.
var existingConnectionName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.+-]{0,254}$`)
var sshUser = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]{0,63}$`)
var sshAlias = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,252}$`)

// EditableConnectionName reports whether a captured context name belongs to
// the portable subset this version can edit. The NAME is immutable (context
// rename is not atomic); '+'-named existing contexts keep their definition.
func EditableConnectionName(name string) bool { return connectionName.MatchString(name) }

// ValidateSSHConnection is pure: it validates literal public metadata and returns
// a safe review URL. It never repairs input, contacts Docker or echoes bad input.
func ValidateSSHConnection(in SSHConnection) (string, error) {
	if !connectionName.MatchString(in.Name) || in.Name == "default" {
		return "", fmt.Errorf("context name must be 1–63 ASCII letters/digits/_.-, starting with a letter or digit; default is reserved")
	}
	host := in.Host
	if strings.HasPrefix(host, "[") && strings.HasSuffix(host, "]") {
		ip := net.ParseIP(host[1 : len(host)-1])
		if ip == nil || !strings.Contains(host, ":") {
			return "", fmt.Errorf("invalid bracketed IPv6 host")
		}
	} else if !sshAlias.MatchString(host) || strings.Contains(host, "..") || strings.HasSuffix(host, "-") {
		return "", fmt.Errorf("choose a literal DNS name, IPv4, bracketed IPv6 or SSH alias")
	}
	if in.User != "" && !sshUser.MatchString(in.User) {
		return "", fmt.Errorf("invalid SSH user")
	}
	if in.Port != "" {
		n, e := strconv.Atoi(in.Port)
		if e != nil || n < 1 || n > 65535 || strconv.Itoa(n) != in.Port {
			return "", fmt.Errorf("SSH port must be a literal integer 1–65535 without leading zeroes")
		}
		host = net.JoinHostPort(strings.Trim(host, "[]"), strconv.Itoa(n))
	}
	u := url.URL{Scheme: "ssh", Host: host}
	if in.User != "" {
		u.User = url.User(in.User)
	}
	return u.String(), nil
}

// CreateConnection writes Docker context metadata only. It does not test a
// daemon, select a context, or edit SSH configuration. Failures may be partial;
// never roll back automatically after an uncertain CLI result.
func (d Docker) CreateConnection(parent context.Context, in SSHConnection) (Connection, error) {
	address, err := ValidateSSHConnection(in)
	if err != nil {
		return Connection{}, err
	}
	ctx, cancel := context.WithTimeout(parent, connectionBudget)
	defer cancel()
	rows, err := d.Connections(ctx)
	if err != nil {
		return Connection{}, err
	}
	for _, c := range rows {
		if c.Name == in.Name {
			return Connection{}, fmt.Errorf("Docker context already exists")
		}
	}
	if _, err = d.Exec.Run(ctx, "context", "create", in.Name, "--docker", "host="+address); err != nil {
		return Connection{}, fmt.Errorf("context creation failed or outcome uncertain; refresh Connections before retrying")
	}
	c, _, err := inspectConnection(ctx, d.Exec, in.Name)
	if err != nil || c.Kind != "SSH" || c.Address != address || c.Disabled != "" {
		return Connection{}, fmt.Errorf("context creation could not be verified; refresh Connections (no automatic rollback)")
	}
	return c, nil
}

// SSHAddressFields splits a validated SSH endpoint URL back into literal form
// fields (Host/User/Port) for edit-form prefill. It accepts only addresses that
// ValidateSSHConnection can reproduce byte-for-byte; anything else is refused.
func SSHAddressFields(address string) (SSHConnection, bool) {
	var in SSHConnection
	u, err := url.Parse(address)
	if err != nil || u.Scheme != "ssh" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.Opaque != "" || (u.Path != "" && u.Path != "/") {
		return in, false
	}
	if u.User != nil {
		if _, ok := u.User.Password(); ok {
			return in, false
		}
		in.User = u.User.Username()
	}
	h := u.Hostname()
	if h == "" {
		return in, false
	}
	if strings.Contains(h, ":") {
		h = "[" + h + "]"
	}
	in.Host, in.Port = h, u.Port()
	got, err := ValidateSSHConnection(SSHConnection{Name: "validation", Host: in.Host, User: in.User, Port: in.Port})
	if err != nil || got != address {
		return SSHConnection{}, false
	}
	return in, true
}

// UpdateConnection edits Docker context endpoint metadata of a captured
// connection. EDITABLE: Host/User/Port only — the context NAME is immutable in
// this version because context rename is not atomic in the Docker CLI.
// Metadata-only: it never touches SSH keys, known_hosts or server resources,
// and never rolls back automatically after an uncertain CLI result.
func (d Docker) UpdateConnection(parent context.Context, c Connection, input SSHConnection) (Connection, error) {
	if c.Name == "" || c.Identity == "" || !existingConnectionName.MatchString(c.Name) {
		return Connection{}, fmt.Errorf("invalid captured connection")
	}
	if input.Name != c.Name {
		return Connection{}, fmt.Errorf("connection name cannot be changed")
	}
	if c.Name == "default" {
		return Connection{}, fmt.Errorf("the default Docker context cannot be edited")
	}
	if c.Name == d.Endpoint.Context {
		return Connection{}, fmt.Errorf("the app-active Docker context cannot be edited; switch to Local first")
	}
	address, err := ValidateSSHConnection(input)
	if err != nil {
		return Connection{}, err
	}
	ctx, cancel := context.WithTimeout(parent, connectionBudget)
	defer cancel()
	// Revalidate the captured definition immediately before the metadata
	// write: stale rows and non-SSH rows are refused, never half-applied.
	fresh, _, err := inspectConnection(ctx, d.Exec, c.Name)
	if err != nil {
		return Connection{}, err
	}
	if fresh.Identity != c.Identity {
		return Connection{}, fmt.Errorf("Docker context definition changed; refresh Connections")
	}
	if fresh.Kind != "SSH" {
		return Connection{}, fmt.Errorf("only SSH contexts can be edited")
	}
	if _, err = d.Exec.Run(ctx, "context", "update", c.Name, "--docker", "host="+address); err != nil {
		return Connection{}, fmt.Errorf("context update failed or outcome uncertain; refresh Connections before retrying")
	}
	after, _, err := inspectConnection(ctx, d.Exec, c.Name)
	if err != nil || after.Name != c.Name || after.Kind != "SSH" || after.Address != address || after.Disabled != "" {
		return Connection{}, fmt.Errorf("context update could not be verified; refresh Connections (no automatic rollback)")
	}
	return after, nil
}

const connectionLimit = 128
const connectionBudget = 15 * time.Second
const connectionListFormat = `{"Name":{{json .Name}},"Current":{{json .Current}},"DockerEndpoint":{{json .DockerEndpoint}}}`

type connectionCapture struct {
	Executor
	remaining int
}

func (r *connectionCapture) Run(ctx context.Context, args ...string) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	b, err := r.Executor.Run(ctx, args...)
	r.remaining -= len(b)
	if r.remaining < 0 {
		return nil, ErrOutputLimit
	}
	if e := ctx.Err(); e != nil {
		return nil, e
	}
	return b, err
}

func connectionReadError(ctx context.Context, err error, message string) error {
	if errors.Is(err, ErrOutputLimit) {
		return ErrOutputLimit
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if errors.Is(err, context.Canceled) {
		return context.Canceled
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return context.DeadlineExceeded
	}
	return fmt.Errorf("%s", message)
}

// endpointAddress retains only transport metadata, never arbitrary inspect data.
func endpointAddress(host string) (kind, address, disabled string) {
	if host == "" || len(host) > 2048 || safetext.OneLine(host) != host {
		return "", "", "Invalid endpoint metadata"
	}
	u, err := url.Parse(host)
	if err != nil || u.RawQuery != "" || u.ForceQuery || strings.Contains(host, "#") || u.Opaque != "" {
		return "", "", "Invalid endpoint metadata"
	}
	if u.User != nil {
		if _, ok := u.User.Password(); ok {
			return "", "", "Credential-bearing endpoint is unsupported"
		}
	}
	switch u.Scheme {
	case "unix", "npipe":
		if u.User != nil {
			return "", "", "Invalid local endpoint"
		}
		return "Local", host, ""
	case "ssh":
		if u.Hostname() == "" || (u.Path != "" && u.Path != "/") {
			return "", "", "Unsupported SSH endpoint"
		}
		h := u.Hostname()
		if strings.Contains(h, ":") {
			h = "[" + h + "]"
		}
		user := ""
		if u.User != nil {
			user = u.User.Username()
		}
		if _, err := ValidateSSHConnection(SSHConnection{Name: "validation", Host: h, User: user, Port: u.Port()}); err != nil {
			return "", "", "Unsafe SSH endpoint metadata"
		}
		return "SSH", u.String(), ""
	default:
		return "", "", "Unsupported transport (Local and SSH only)"
	}
}

func inspectConnection(ctx context.Context, r Executor, name string) (Connection, Endpoint, error) {
	c := Connection{Name: name}
	b, err := r.Run(ctx, "context", "inspect", name)
	if err != nil {
		return c, Endpoint{}, connectionReadError(ctx, err, "cannot inspect Docker context metadata")
	}
	if len(b) > OutputLimit {
		return c, Endpoint{}, ErrOutputLimit
	}
	var rows []struct {
		Name      string
		Endpoints struct{ Docker struct{ Host string } }
	}
	if json.Unmarshal(b, &rows) != nil || len(rows) != 1 || rows[0].Name != name {
		return c, Endpoint{}, fmt.Errorf("invalid Docker context metadata")
	}
	c.Kind, c.Address, c.Disabled = endpointAddress(rows[0].Endpoints.Docker.Host)
	ep := Endpoint{Context: name, fingerprint: sha256.Sum256(b), transport: c.Kind, address: c.Address}
	c.Identity = ep.Identity()
	return c, ep, nil
}

func (d Docker) Connections(parent context.Context) ([]Connection, error) {
	ctx, cancel := context.WithTimeout(parent, connectionBudget)
	defer cancel()
	d.Exec = &connectionCapture{Executor: d.Exec, remaining: OutputLimit}
	b, err := d.Exec.Run(ctx, "context", "ls", "--format", connectionListFormat)
	if err != nil {
		return nil, connectionReadError(ctx, err, "cannot list Docker contexts")
	}
	if len(b) > OutputLimit {
		return nil, ErrOutputLimit
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	rows := []Connection{}
	seen := map[string]bool{}
	for {
		var row struct {
			Name           string
			Current        *bool
			DockerEndpoint *string
		}
		err = dec.Decode(&row)
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("invalid Docker context list")
		}
		if len(rows) >= connectionLimit {
			return nil, fmt.Errorf("Docker context count exceeds safety limit")
		}
		if row.Current == nil || row.DockerEndpoint == nil || !existingConnectionName.MatchString(row.Name) || seen[row.Name] {
			return nil, fmt.Errorf("unsafe, incomplete or duplicate Docker context metadata")
		}
		seen[row.Name] = true
		// Reject rather than retain list endpoint URIs; inspect is authoritative.
		c, _, e := inspectConnection(ctx, d.Exec, row.Name)
		if e != nil {
			return nil, e
		}

		c.Current = *row.Current
		rows = append(rows, c)
		if err = ctx.Err(); err != nil {
			return nil, err
		}
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].Name < rows[j].Name })
	return rows, nil
}

func (d Docker) Connect(parent context.Context, c Connection) (Docker, error) {
	ctx, cancel := context.WithTimeout(parent, connectionBudget)
	defer cancel()
	if !existingConnectionName.MatchString(c.Name) || c.Identity == "" {
		return d, fmt.Errorf("invalid captured connection")
	}
	fresh, ep, err := inspectConnection(ctx, d.Exec, c.Name)
	if err != nil {
		return d, err
	}
	if fresh.Identity != c.Identity {
		return d, fmt.Errorf("Docker context definition changed; refresh Connections")
	}
	if fresh.Disabled != "" {
		return d, fmt.Errorf("%s", fresh.Disabled)
	}
	// Keep the named identity and definition checks, but never re-resolve the
	// transport through mutable context metadata at command execution time.
	ep.executionAddress = fresh.Address
	next := Docker{Exec: d.Exec, Endpoint: ep, Store: d.Store, reads: &readState{}, sdk: &sdkSession{}}
	if err = next.Check(ctx); err != nil {
		return d, connectionReadError(ctx, err, "cannot connect to Docker endpoint; check Docker and SSH configuration")
	}
	// The read-only version check does not authorize changing CLI current context.
	if err = next.verify(ctx); err != nil {
		return d, connectionReadError(ctx, err, "cannot verify Docker context definition; refresh Connections")
	}
	d.InvalidateReadCache()
	return next, nil
}

// RemoveConnection removes only unused context metadata, never server resources.
func (d Docker) RemoveConnection(parent context.Context, c Connection) error {
	if !existingConnectionName.MatchString(c.Name) {
		return fmt.Errorf("invalid captured connection")
	}
	if c.Name == "" || c.Identity == "" || c.Name == "default" || c.Name == d.Endpoint.Context {
		return fmt.Errorf("default and app-active Docker contexts cannot be removed")
	}
	ctx, cancel := context.WithTimeout(parent, connectionBudget)
	defer cancel()
	rows, err := d.Connections(ctx)
	if err != nil {
		return err
	}
	found := false
	for _, fresh := range rows {
		if fresh.Name != c.Name {
			continue
		}
		found = true
		if fresh.Current {
			return fmt.Errorf("CLI-current Docker context cannot be removed")
		}
		if fresh.Identity != c.Identity {
			return fmt.Errorf("Docker context definition changed; refresh Connections")
		}
	}
	if !found {
		return fmt.Errorf("Docker context no longer exists; refresh Connections")
	}
	// Recheck captured definition immediately before the non-force metadata write.
	fresh, _, err := inspectConnection(ctx, d.Exec, c.Name)
	if err != nil {
		return err
	}
	if fresh.Identity != c.Identity {
		return fmt.Errorf("Docker context definition changed; refresh Connections")
	}
	if _, err = d.Exec.Run(ctx, "context", "rm", c.Name); err != nil {
		return fmt.Errorf("context removal failed or outcome uncertain; refresh Connections before retrying")
	}
	rows, err = d.Connections(ctx)
	if err != nil {
		return fmt.Errorf("context removal could not be verified; refresh Connections (no automatic rollback)")
	}
	for _, fresh := range rows {
		if fresh.Name == c.Name {
			return fmt.Errorf("context still exists after removal; refresh Connections")
		}
	}
	return nil
}

func (d Docker) ActiveConnection() Connection {
	kind, address, disabled := endpointAddress(d.Endpoint.Host)
	if d.Endpoint.Context != "" {
		kind, address = d.Endpoint.transport, d.Endpoint.address
		disabled = ""
		if kind == "" {
			disabled = "Transport metadata unavailable"
		}
	}
	return Connection{Name: d.Endpoint.Context, Kind: kind, Address: address, Identity: d.Endpoint.Identity(), Disabled: disabled}
}
