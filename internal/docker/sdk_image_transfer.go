package docker

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"

	"github.com/distribution/reference"
	"github.com/moby/moby/api/types/registry"
	"github.com/moby/moby/client"
)

// sdkRegistryResolver resolves credentials for a normalized registry host. A nil
// resolver requests anonymous access; it never reads Docker configuration.
type sdkRegistryResolver func(context.Context, string) (registry.AuthConfig, error)

var errSDKImageTransfer = errors.New("image transfer failed")

// Transfer methods are low-level only: callers must capture and revalidate the
// endpoint and exact target and reconcile cache state even after cancellation.
func (s *sdkAdapter) pullImage(ctx context.Context, target string, resolve sdkRegistryResolver) error {
	return s.transferImage(ctx, target, resolve, false)
}

func (s *sdkAdapter) pushImage(ctx context.Context, target string, resolve sdkRegistryResolver) error {
	return s.transferImage(ctx, target, resolve, true)
}

func (s *sdkAdapter) transferImage(ctx context.Context, target string, resolve sdkRegistryResolver, push bool) error {
	ref, err := reference.ParseNormalizedNamed(target)
	if err != nil {
		return errors.New("invalid image reference")
	}
	if push {
		if _, ok := ref.(reference.NamedTagged); !ok {
			return errors.New("push requires a tagged image reference")
		}
		if _, ok := ref.(reference.Digested); ok {
			return errors.New("push cannot use a digest")
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	auth := ""
	if resolve != nil {
		cfg, err := resolve(ctx, reference.Domain(ref))
		if err != nil {
			return sdkTransferError(ctx, err)
		}
		encoded, err := json.Marshal(cfg)
		if err != nil {
			return errSDKImageTransfer
		}
		auth = base64.URLEncoding.EncodeToString(encoded)
	}
	var body io.ReadCloser
	if push {
		body, err = s.client.ImagePush(ctx, target, client.ImagePushOptions{RegistryAuth: auth})
	} else {
		body, err = s.client.ImagePull(ctx, target, client.ImagePullOptions{RegistryAuth: auth})
	}
	if err != nil {
		return sdkTransferError(ctx, err)
	}
	defer body.Close()
	limited := &io.LimitedReader{R: body, N: OutputLimit + 1}
	dec := json.NewDecoder(limited)
	count := 0
	for {
		var msg struct {
			Error       string `json:"error"`
			ErrorDetail struct {
				Message string `json:"message"`
			} `json:"errorDetail"`
		}
		err := dec.Decode(&msg)
		if limited.N == 0 {
			return ErrOutputLimit
		}
		if err == io.EOF {
			if count == 0 {
				return errSDKImageTransfer
			}
			return ctx.Err()
		}
		if err != nil {
			return sdkTransferError(ctx, err)
		}
		count++
		if msg.Error != "" || msg.ErrorDetail.Message != "" {
			return errSDKImageTransfer
		}
	}
}

func sdkTransferError(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if errors.Is(err, context.Canceled) {
		return context.Canceled
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return context.DeadlineExceeded
	}
	if errors.Is(err, ErrOutputLimit) {
		return ErrOutputLimit
	}
	return errSDKImageTransfer
}
