// Command soundgasm is a Silo metadata plugin for recordings from
// soundgasm.net, kept in an audiobook library.
package main

import (
	"context"
	_ "embed"
	"strings"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/structpb"

	pluginv1 "github.com/Silo-Server/silo-plugin-sdk/pkg/pluginproto/silo/plugin/v1"
	"github.com/Silo-Server/silo-plugin-sdk/pkg/pluginsdk/runtime"

	"github.com/gamingeek999/silo-plugin-metadata-soundgasm/internal/soundgasm"
)

const id = "soundgasm" // the manifest's capability ID

var version string // set at build time

//go:embed manifest.json
var manifestJSON []byte

func main() {
	runtime.ServeManifestWithOptions(manifestJSON, version, runtime.CapabilityServers{
		MetadataProvider: &server{api: soundgasm.New(soundgasm.Base, 500*time.Millisecond)},
	})
}

type server struct {
	pluginv1.UnimplementedMetadataProviderServer
	api *soundgasm.Client
}

// book is a performer or a recording as Silo shows it.
type book struct {
	id, title, listed, overview, performer string
	genres                                 []string
}

const maxGenres = 12

func fromRecording(r *soundgasm.Recording) *book {
	tags := r.Tags()
	return &book{id: r.ID(), title: soundgasm.PlainTitle(r.Title), listed: r.Title, overview: r.Description,
		performer: r.User, genres: tags[:min(len(tags), maxGenres)]}
}

func fromProfile(p *soundgasm.Profile) *book {
	tags := p.Tags()
	return &book{id: p.User, title: p.User, overview: p.Overview(), performer: p.User, genres: tags[:min(len(tags), maxGenres)]}
}

func (s *server) get(ctx context.Context, ref string) (*book, error) {
	user, slug, one := strings.Cut(ref, "/")
	if one {
		r, err := s.api.Recording(ctx, user, slug)
		if err != nil || r == nil {
			return nil, failed(err)
		}
		return fromRecording(r), nil
	}
	p, err := s.api.Profile(ctx, user)
	if err != nil || p == nil {
		return nil, failed(err)
	}
	return fromProfile(p), nil
}

// failed marks an outage as temporary, so Silo tries the item again later.
func failed(err error) error {
	if err == nil {
		return nil
	}
	return status.Error(codes.Unavailable, err.Error())
}

func isAudiobook(t string) bool { return strings.EqualFold(strings.TrimSpace(t), "audiobook") }

func ids(ref string) *structpb.Struct {
	return &structpb.Struct{Fields: map[string]*structpb.Value{id: structpb.NewStringValue(ref)}}
}

func (b *book) aliases() []*pluginv1.TitleAlias {
	if b.listed == "" || b.listed == b.title {
		return nil
	}
	return []*pluginv1.TitleAlias{{Title: b.listed, Kind: "alternate"}}
}

func (b *book) result(itemType string) *pluginv1.ProviderSearchResult {
	return &pluginv1.ProviderSearchResult{ProviderId: b.id, ProviderIds: ids(b.id), ItemType: itemType,
		Title: b.title, Overview: b.overview, TitleAliases: b.aliases()}
}

func (s *server) Search(ctx context.Context, req *pluginv1.SearchMetadataRequest) (*pluginv1.SearchMetadataResponse, error) {
	resp := &pluginv1.SearchMetadataResponse{}
	if !isAudiobook(req.GetItemType()) {
		return resp, nil
	}
	if ref := req.GetProviderIds().GetFields()[id].GetStringValue(); ref != "" {
		b, err := s.get(ctx, ref)
		if err != nil {
			return nil, err
		}
		if b != nil {
			resp.Results = append(resp.Results, b.result(req.GetItemType()))
			return resp, nil
		}
	}
	match, others, err := s.api.Find(ctx, req.GetQuery())
	if err != nil {
		return nil, failed(err)
	}
	if match != nil {
		var b *book
		if match.Recording != nil {
			b = fromRecording(match.Recording)
		} else {
			b = fromProfile(match.Profile)
		}
		r := b.result(req.GetItemType())
		// It is established that this text names this book. Silo compares
		// titles and would stumble over "performer - " or a cut-off end.
		r.TitleAliases = append(r.TitleAliases, &pluginv1.TitleAlias{Title: req.GetQuery(), Kind: "alternate"})
		resp.Results = append(resp.Results, r)
	}
	for i := range others {
		resp.Results = append(resp.Results, fromRecording(&others[i]).result(req.GetItemType()))
	}
	return resp, nil
}

func (s *server) GetMetadata(ctx context.Context, req *pluginv1.GetMetadataRequest) (*pluginv1.GetMetadataResponse, error) {
	resp := &pluginv1.GetMetadataResponse{}
	ref := req.GetProviderId()
	if ref == "" {
		ref = req.GetProviderIds().GetFields()[id].GetStringValue()
	}
	if ref == "" || !isAudiobook(req.GetItemType()) {
		return resp, nil
	}
	b, err := s.get(ctx, ref)
	if err != nil || b == nil {
		return resp, err
	}
	resp.Item = &pluginv1.MetadataItem{
		ProviderId: b.id, ProviderIds: ids(b.id), ItemType: req.GetItemType(), Title: b.title, Overview: b.overview,
		Genres: b.genres, Studios: []string{"Soundgasm"}, ContentRating: "XXX", TitleAliases: b.aliases(),
		People: []*pluginv1.PersonRecord{{Name: b.performer, Kind: "Author"}, {Name: b.performer, Kind: "Narrator", SortOrder: 1}},
	}
	return resp, nil
}

// GetImages has nothing to give: the site has no pictures.
func (s *server) GetImages(context.Context, *pluginv1.GetImagesRequest) (*pluginv1.GetImagesResponse, error) {
	return &pluginv1.GetImagesResponse{}, nil
}
