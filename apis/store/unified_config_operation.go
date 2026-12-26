package store

import (
	"context"

	configv1 "github.com/pole-io/specification/source/go/api/v1/config"
)

type ConfigOperation struct {
	Actor     string `json:"actor"`
	ActorName string `json:"actorName,omitempty"`
	At        string `json:"at"`
	Kind      string `json:"kind"`
}

type ConfigFilePage struct {
	List       *configv1.ConfigFileList
	Operations []*ConfigOperation
}

type ConfigFileOperationReader interface {
	ListConfigFilesWithOperations(context.Context, *configv1.ListConfigFilesRequest) (*ConfigFilePage, error)
}

type configActorKey struct{}

func WithConfigActor(ctx context.Context, actor string) context.Context {
	return context.WithValue(ctx, configActorKey{}, actor)
}

func ConfigActor(ctx context.Context) string {
	actor, _ := ctx.Value(configActorKey{}).(string)
	return actor
}
