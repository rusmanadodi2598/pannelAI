// Package schema holds request/response DTOs and their validation rules.
//
// @file      internal/schema/media_models.go
// @for       The §7.10 media model catalog: which model ids the gateway can draw, animate, voice, or transcribe.
// @uses      internal/domain.
// @reason    The data-plane model list is the chat catalog, so a client that discovers models through it and then asks one of them for a picture gets a refusal. The registry already names each media model and the knobs it reads, and this is the shape that reaches a client without its having to carry a provider table of its own.
// @author    Dodi Rusmana <rusmanadodi@kentangtech.com>
// @layer     schema
// @stability stable
// @since     2026-10-25
package schema

// MediaModelQuery is the `kind` the caller asks the catalog about. The four kinds
// are the ones whose models the registry names; a search or embedding call carries
// no model to choose.
type MediaModelQuery struct {
	Kind string `validate:"required,oneof=image video tts stt"`
}

// MediaModel is one routable media model. `id` is already in the form the media
// routes take (`provider/model`), and `params` names the knobs that model's entry
// declares, so a client can offer them without knowing the provider.
type MediaModel struct {
	ID      string   `json:"id"`
	Object  string   `json:"object"`
	OwnedBy string   `json:"owned_by"`
	Kind    string   `json:"kind"`
	Params  []string `json:"params,omitempty"`
}

// MediaModelList is the catalog answer, in the OpenAI list shape the model routes
// already use. A provider that passes model ids through names none of them, so it
// appears in no row and the client is expected to allow a typed id.
type MediaModelList struct {
	Object string       `json:"object"`
	Data   []MediaModel `json:"data"`
}

// DecodeMediaModelQuery validates one kind word.
func DecodeMediaModelQuery(kind string) (MediaModelQuery, error) {
	query := MediaModelQuery{Kind: kind}
	if err := ValidateStruct(query); err != nil {
		return MediaModelQuery{}, err
	}
	return query, nil
}
