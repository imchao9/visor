package protocol

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestOMPHeartbeatCatalogWireCompatibility(t *testing.T) {
	absent, err := json.Marshal(NodeHeartbeatPayload{})
	if err != nil || strings.Contains(string(absent), "omp_models") {
		t.Fatalf("legacy heartbeat has a catalog: %s %v", absent, err)
	}
	empty := []string{}
	cleared, err := json.Marshal(NodeHeartbeatPayload{OMPModels: &empty})
	if err != nil || !strings.Contains(string(cleared), `"omp_models":[]`) {
		t.Fatalf("explicit catalog removal lost: %s %v", cleared, err)
	}
	var payload NodeHeartbeatPayload
	if err := json.Unmarshal(cleared, &payload); err != nil || payload.OMPModels == nil || len(*payload.OMPModels) != 0 {
		t.Fatalf("catalog removal failed to round trip: %+v %v", payload, err)
	}
}
