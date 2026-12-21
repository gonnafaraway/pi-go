package agent

type MCPTool struct {
	Name, Exposure, Description string
}

type MCPServer struct {
	ProjectOverride, InProject bool
	Temporary                  bool
	Transport, Exposure        string
	Inventory                  []MCPTool
	Name                       string
	State                      string
	Tools                      int
	OAuth                      bool
}
