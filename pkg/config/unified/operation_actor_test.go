package unified

import (
	"context"
	"errors"
	"testing"

	configv1 "github.com/pole-io/specification/source/go/api/v1/config"
	"github.com/pole-io/specification/source/go/api/v1/model"

	"github.com/pole-io/pole-server/apis/store"
)

type operationActorAuthorizer struct {
	denied string
	calls  []Action
}

func (a *operationActorAuthorizer) Authorize(_ context.Context, key *configv1.ConfigKey, action Action) (string, error) {
	a.calls = append(a.calls, action)
	if key.Environment == a.denied {
		return "", ErrAccessDenied
	}
	return "verified-user", nil
}

type operationActorGroupStore struct {
	store.UnifiedConfigStore
	old       *store.ConfigGroup
	actor     string
	input     store.ConfigGroup
	saves     int
	saveError error
}

func (s *operationActorGroupStore) ListConfigGroups(context.Context, string, string, int) ([]store.ConfigGroup, error) {
	return nil, nil
}

func (s *operationActorGroupStore) ReadConfigGroup(context.Context, string) (*store.ConfigGroup, error) {
	return s.old, nil
}

func (s *operationActorGroupStore) SaveConfigGroup(ctx context.Context, group store.ConfigGroup, _ string) (*store.ConfigGroup, error) {
	s.actor = store.ConfigActor(ctx)
	s.input = group
	s.saves++
	return &group, s.saveError
}

func (s *operationActorGroupStore) DeleteConfigGroup(context.Context, string, string) error {
	return nil
}

func TestSaveGroupPassesAuthorizedActorAndDiscardsClientOperation(t *testing.T) {
	ctx := store.WithConfigActor(context.Background(), "forged-context")
	repository := &operationActorGroupStore{}
	auth := &operationActorAuthorizer{}
	service, err := New(repository, auth)
	if err != nil {
		t.Fatal(err)
	}
	group := store.ConfigGroup{
		Name: "group", Environments: []string{"dev", "prod"},
		LastOperation: &store.ConfigOperation{Actor: "forged-input", At: "2020-01-01T00:00:00Z", Kind: "save"},
	}
	if _, err := service.SaveGroup(ctx, group, ""); err != nil {
		t.Fatal(err)
	}
	if repository.saves != 1 || repository.actor != "verified-user" || repository.input.LastOperation != nil {
		t.Fatalf("untrusted operation reached storage: actor=%q group=%+v saves=%d", repository.actor, repository.input, repository.saves)
	}
	for _, action := range auth.calls {
		if action != ActionManage {
			t.Fatalf("unexpected authorization action %q", action)
		}
	}
	if len(auth.calls) != 2 {
		t.Fatalf("expected all environments authorized, got %v", auth.calls)
	}

	repository.old = &store.ConfigGroup{Name: "group", Environments: []string{"dev", "prod"}, Revision: "3c5688b7-29dd-4d75-8997-5041d8d82c60"}
	auth.denied = "prod"
	group.Environments = []string{"dev"}
	if _, err := service.SaveGroup(ctx, group, repository.old.Revision); err == nil {
		t.Fatal("removing an unauthorized existing environment succeeded")
	}
	if repository.saves != 1 {
		t.Fatal("denied operation reached storage")
	}

	auth.denied = ""
	repository.saveError = errors.New("storage unavailable")
	if _, err := service.SaveGroup(ctx, group, repository.old.Revision); err == nil {
		t.Fatal("storage failure was suppressed")
	}
}

type operationActorFileStore struct {
	*fileTestStore
	actor         string
	groupRevision string
	creates       int
}

func (s *operationActorFileStore) SaveConfigFileTemplate(ctx context.Context, template *configv1.ConfigFileTemplate, expected uint64) (*configv1.ConfigFileTemplate, error) {
	s.actor = store.ConfigActor(ctx)
	return s.fileTestStore.SaveConfigFileTemplate(ctx, template, expected)
}

func (s *operationActorFileStore) CreateConfigFileInGroup(ctx context.Context, template *configv1.ConfigFileTemplate, expected string) (*configv1.ConfigFileTemplate, error) {
	s.actor = store.ConfigActor(ctx)
	s.groupRevision = expected
	s.creates++
	return template, nil
}

func TestSaveFileTemplatePassesAuthorizedActorToBothStorePaths(t *testing.T) {
	for _, revision := range []string{"", "3c5688b7-29dd-4d75-8997-5041d8d82c60"} {
		t.Run(revision, func(t *testing.T) {
			repository := &operationActorFileStore{fileTestStore: &fileTestStore{}}
			auth := &operationActorAuthorizer{}
			service, err := New(repository, auth)
			if err != nil {
				t.Fatal(err)
			}
			request := &configv1.SaveFileTemplateRequest{Template: &configv1.ConfigFileTemplate{
				Key: &configv1.ConfigFileKey{Group: "group", Name: "name"}, Environments: []string{"dev", "prod"},
				Definition: &configv1.ConfigDefinition{Engine: "literal", Content: []byte("value")},
			}}
			ctx := store.WithConfigActor(context.Background(), "forged-context")
			response := service.SaveFileTemplateAtGroupRevision(ctx, request, revision)
			if response.GetCode() != uint32(model.Code_ExecuteSuccess) {
				t.Fatalf("save failed: %v", response)
			}
			if repository.actor != "verified-user" || repository.groupRevision != revision {
				t.Fatalf("actor=%q groupRevision=%q", repository.actor, repository.groupRevision)
			}
			if revision == "" && (repository.saves != 1 || repository.creates != 0) || revision != "" && (repository.saves != 0 || repository.creates != 1) {
				t.Fatalf("wrong store path: saves=%d creates=%d", repository.saves, repository.creates)
			}
			if len(auth.calls) != 2 || auth.calls[0] != ActionManage || auth.calls[1] != ActionManage {
				t.Fatalf("incorrect authorization actions: %v", auth.calls)
			}
		})
	}

	repository := &operationActorFileStore{fileTestStore: &fileTestStore{}}
	service, err := New(repository, &operationActorAuthorizer{denied: "prod"})
	if err != nil {
		t.Fatal(err)
	}
	request := &configv1.SaveFileTemplateRequest{Template: &configv1.ConfigFileTemplate{
		Key: &configv1.ConfigFileKey{Group: "group", Name: "name"}, Environments: []string{"dev", "prod"},
		Definition: &configv1.ConfigDefinition{Engine: "literal"},
	}}
	response := service.SaveFileTemplateAtGroupRevision(context.Background(), request, "3c5688b7-29dd-4d75-8997-5041d8d82c60")
	if response.GetCode() != uint32(model.Code_AuthTokenForbidden) || repository.creates != 0 || repository.saves != 0 {
		t.Fatalf("denied operation reached storage: %v", response)
	}
}
