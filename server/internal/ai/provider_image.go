package ai

import "github.com/nwverse/persona/server/internal/proto"

// ProviderModelNoImageInput reports whether the provider's catalog explicitly marks model as not accepting image input
// (ImageInput != nil && !*ImageInput). Unlisted models or models with nil ImageInput return false (unknown).
func ProviderModelNoImageInput(models []proto.ProviderModel, model string) bool {
	for _, candidate := range models {
		if candidate.ID != model {
			continue
		}
		return candidate.ImageInput != nil && !*candidate.ImageInput
	}
	return false
}
