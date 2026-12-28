package topology

import "slices"

// Migrate is a stored canvas in the current schema; one from an older schema is copied, not changed.
func Migrate(c *Canvas) *Canvas {
	if c.SchemaVersion == CurrentSchemaVersion {
		return c
	}
	out := *c
	out.SchemaVersion = CurrentSchemaVersion
	out.Nodes = slices.Clone(c.Nodes)
	out.Edges = slices.Clone(c.Edges)
	for i := range out.Nodes {
		n := &out.Nodes[i]
		if n.Type == NodeService && n.Data.ServiceID == "" {
			n.Data.ServiceID = n.ID
		}
	}
	return &out
}
