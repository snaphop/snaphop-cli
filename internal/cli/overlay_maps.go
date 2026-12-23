package cli

import "encoding/json"

// mapsOverlay is what SnapHop Maps' tool file cannot say: the map's id as a positional argument,
// examples, what to do when an answer is lost (the service's guide, "When a connection drops"), its
// refusal hints, and its own exit status, 5, for a map saved whose publication was refused.
var mapsOverlay = overlay{
	tools: map[string]toolOverlay{
		"get_installation": {example: "snaphop maps get-installation"},
		"create_map": {
			example: `snaphop maps create-map --name "Coffee in Lisbon" --markers '[{"position": [-9.1427, 38.7107], "title": "A Brasileira"}]'`,
			lost:    "The map may have been created. Run `snaphop maps list-maps` and look for it by name before creating it again, or you may have two.",
		},
		"list_maps": {example: "snaphop maps list-maps"},
		"get_map":   {positional: "id", example: "snaphop maps get-map MAP_ID"},
		"update_map": {
			positional: "id", example: "snaphop maps update-map MAP_ID --style positron",
			lost: "The change may have been saved and published. Run `snaphop maps get-map ID` and compare its draft with the change before repeating it.",
		},
		"publish_map": {
			positional: "id", example: "snaphop maps publish-map MAP_ID",
			lost: "It may have been published. Run `snaphop maps get-map ID`: unpublishedChanges false means it was. Repeating publishes another release and counts against the publication limit.",
		},
		"list_releases": {positional: "id", example: "snaphop maps list-releases MAP_ID"},
		"rollback_map": {
			positional: "id", example: "snaphop maps rollback-map MAP_ID --release 1",
			lost: "It may have been made live. Run `snaphop maps get-map ID`: if activeRelease is the release you asked for, it was.",
		},
		"withdraw_map": {
			positional: "id", example: "snaphop maps withdraw-map MAP_ID --yes",
			lost: "It is safe to repeat: MAP_NOT_FOUND then means the first request withdrew it.",
		},
		"list_activity": {example: "snaphop maps list-activity"},
	},
	refusals: map[string]string{
		"MAP_INVALID":            "error.fields names every refused field by its path, such as markers[3].position. Positions are [longitude, latitude].",
		"MAP_NOT_FOUND":          "Run `snaphop maps list-maps` for the ids this token can reach.",
		"MAP_LIMIT_REACHED":      "The workspace holds as many maps as it may. Withdraw one it no longer needs with `snaphop maps withdraw-map ID --yes`.",
		"DRAFT_CHANGED":          "Read the map again with `snaphop maps get-map ID` and redo the change.",
		"RELEASE_UNAVAILABLE":    "Run `snaphop maps list-releases ID` for the releases that can be made live. A map never published has none.",
		"ACTIVE_RELEASE_CHANGED": "Another release went live since you looked. Run `snaphop maps list-releases ID` and decide again.",
	},
	done:         mapsDone,
	refuseAPIKey: true,
	scopes:       "maps:workspace:read, or maps:workspace:write to create, change and publish maps",
}

// mapsDone is exit status 5 for a map that was saved but whose publication was refused, which the
// answer's publicationError says; what is not an object has none.
func mapsDone(inv *invocation, structured json.RawMessage) int {
	var answer struct {
		ID               string          `json:"id"`
		PublicationError json.RawMessage `json:"publicationError"`
	}
	_ = json.Unmarshal(structured, &answer)
	if len(answer.PublicationError) == 0 || string(answer.PublicationError) == "null" {
		return exitOK
	}
	inv.report(Problem{
		Code:    "PUBLICATION_REFUSED",
		Message: "The map is saved as a draft, but its publication was refused; publicationError says why.",
		Hint:    "Once the cause is fixed, run `snaphop maps publish-map " + answer.ID + "`.",
		Detail:  answer.PublicationError,
	})
	return exitUnpublished
}
