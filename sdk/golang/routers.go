package agentuse

// RouteDefinition identifies one module or one registered category.
// For categories a blank path deliberately creates no navigation entry.
type RouteDefinition struct {
	Module   string `json:"module" enum:"explorer,item,agent,device,model,asset,page"`
	Category string `json:"category,omitempty" maxLength:"32"`
	Path     string `json:"path,omitempty" maxLength:"32"`
	Name     string `json:"name,omitempty" maxLength:"40"`
	Icon     string `json:"icon,omitempty" maxLength:"64"`
}

type Route struct {
	RouteDefinition
	SupportsCategory bool     `json:"supports_category"`
	Aliases          []string `json:"aliases,omitempty"`
}

type UpdateRoutes struct {
	Routes []RouteDefinition `json:"routes" nullable:"false"`
}

type SetCategory struct {
	Category string `json:"category" maxLength:"32"`
}
