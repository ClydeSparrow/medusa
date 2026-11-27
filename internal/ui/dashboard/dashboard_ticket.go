package dashboard

// SetTicketLaunchEnabled shows the "+ New from Ticket" row under
// "+ New Workspace". Without ticket_launch the row is hidden and `t` keeps
// answering with its toast.
func (m *Model) SetTicketLaunchEnabled(enabled bool) {
	m.ticketLaunchOn = enabled
	m.rebuildRows()
}
