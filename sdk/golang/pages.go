package agentuse

type Page struct {
	Category       string `json:"category,omitempty" maxLength:"32"`
	AccessInfo     `gorm:"-"`
	PagePath       string `json:"page_path"`
	ConversationID string `json:"conversation_id,omitempty"`
	RunID          string `json:"run_id,omitempty"`
	Name           string `json:"name"`
	Title          string `json:"title"`
	Owner          string `json:"owner"`
	Version        int64  `json:"version"`
	Published      int64  `json:"published"`
	CreatedAt      int64  `json:"created_at"`
	UpdatedAt      int64  `json:"updated_at"`
}

type PageInput struct {
	Category string        `json:"category,omitempty" maxLength:"32"`
	Access   []AccessGrant `json:"access,omitzero" nullable:"false"`
	Name     string        `json:"name"`
	Title    string        `json:"title"`

	Source      string     `json:"source"`
	Assets      []AssetRef `json:"assets,omitempty"`
	BaseVersion int64      `json:"base_version"`
	Publish     bool       `json:"publish"`
}

type PageVersion struct {
	Version   int64  `json:"version"`
	CreatedAt int64  `json:"created_at"`
	CreatedBy string `json:"created_by"`
}

type PageSource struct {
	Source  string     `json:"source"`
	Assets  []AssetRef `json:"assets"`
	Version int64      `json:"version"`
}

type PageRender struct {
	Root    PageNode `json:"root"`
	Version int64    `json:"version"`
}

type PageRevision struct {
	Version     int64 `json:"version"`
	BaseVersion int64 `json:"base_version"`
}

type DataQuery struct {
	Datasource string            `json:"datasource,omitempty"`
	Version    int64             `json:"version,omitempty"`
	Query      string            `json:"query"`
	From       int64             `json:"from,omitempty"`
	To         int64             `json:"to,omitempty"`
	Step       int64             `json:"step,omitempty"`
	Params     map[string]string `json:"params,omitempty"`
}

type DataFrame struct {
	Labels map[string]string `json:"labels,omitempty"`
	Name   string            `json:"name"`
	Fields []DataField       `json:"fields"`
}

type DataField struct {
	Name   string `json:"name"`
	Type   string `json:"type"`
	Values []any  `json:"values"`
}

type RenderRequest struct {
	Source  string            `json:"source,omitempty"`
	Assets  []AssetRef        `json:"assets,omitempty"`
	Name    string            `json:"name,omitempty"`
	Version int64             `json:"version,omitempty"`
	Params  map[string]string `json:"params,omitempty"`
	From    int64             `json:"from,omitempty"`
	To      int64             `json:"to,omitempty"`
	Width   int               `json:"width,omitempty"`
}

type PageNode struct {
	Type     string            `json:"type"`
	Title    string            `json:"title,omitempty"`
	Value    string            `json:"value,omitempty"`
	Unit     string            `json:"unit,omitempty"`
	Span     int               `json:"span,omitempty"`
	Columns  int               `json:"columns,omitempty"`
	Height   int               `json:"height,omitempty"`
	Frames   []DataFrame       `json:"frames,omitempty"`
	Children []PageNode        `json:"children,omitempty"`
	Name     string            `json:"name,omitempty"`
	Version  int64             `json:"version,omitempty"`
	Params   map[string]string `json:"params,omitempty"`
}
