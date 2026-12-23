package plays

// StopServer wires the server's stop, as RunnerConfig.Shutdown does.
func (q *QueueRig) StopServer(stop <-chan struct{}) { q.Runner.shutdown = stop }

// Service is the plays use-cases over the rig's own permissions and runner, as the server wires them.
func (q *QueueRig) Service(repo Repo) *Service {
	s := NewService(repo, q.perm)
	s.SetRunner(q.Runner)
	return s
}

// ReadAlways gives a project a memory every run there is told to read.
func (q *QueueRig) ReadAlways(projectID, name string) {
	q.memories.byProject[projectID] = append(q.memories.byProject[projectID], Memory{ID: name, Title: name, AlwaysIncluded: true})
}
