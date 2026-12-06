package provisioning_test

import "github.com/danielkpl2/surf-spot/internal/audit"

func auditQuery(identityID string) audit.Query {
	return audit.Query{EntityType: "identity", EntityID: identityID}
}

func hasAction(events []audit.Event, action string) bool {
	for _, e := range events {
		if e.Action == action {
			return true
		}
	}
	return false
}
