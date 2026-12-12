package assistant

import "context"

// Optional integrations register once at package initialization.
var selectOwnerMemories func([]OwnerDecision) []OwnerDecision
var syncOwnerWiki func(context.Context, *Service, OwnerDecision)
var ownerWikiCatalog func(project string) string
