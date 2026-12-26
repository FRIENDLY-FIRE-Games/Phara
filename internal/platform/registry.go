package platform

type Descriptor struct {
	ID           string   `json:"id"`
	Label        string   `json:"label"`
	IconKey      string   `json:"iconKey"`
	Route        string   `json:"route"`
	Capabilities []string `json:"capabilities"`
	Enabled      bool     `json:"enabled"`
	Availability string   `json:"availability"`
}
type Registry struct {
	Services []Descriptor `json:"services"`
}

func Services(workspaceReady, messengerEnabled, messengerReady bool) Registry {
	workspaceStatus := "available"
	if !workspaceReady {
		workspaceStatus = "unavailable"
	}
	messengerStatus := "disabled"
	if messengerEnabled {
		messengerStatus = "unavailable"
		if messengerReady {
			messengerStatus = "available"
		}
	}
	return Registry{Services: []Descriptor{
		{ID: "workspace", Label: "Рабочая область", IconKey: "workspace", Route: "/", Capabilities: []string{"workspace-v1"}, Enabled: true, Availability: workspaceStatus},
		{ID: "messenger", Label: "Мессенджер", IconKey: "messenger", Route: "/messenger/", Capabilities: []string{"platform-session-v1", "webhook-v1"}, Enabled: messengerEnabled, Availability: messengerStatus},
	}}
}
