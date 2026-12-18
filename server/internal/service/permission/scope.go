package permission

import (
	"context"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/memory-co/agentuse/internal/workspace"
	sdk "github.com/memory-co/agentuse/sdk/golang"
)

func rank(role string) int {
	switch role {
	case Viewer:
		return 1
	case Use:
		return 2
	case Editor:
		return 3
	case Owner:
		return 4
	}
	return 0
}

// Effective folds personal and namespace grants by maximum privilege. An
// empty principal is used for namespace-only delegation by another device.
func Effective(grants []sdk.AccessGrant, user, owner string) string {
	if user != "" && user == owner {
		return Owner
	}
	best := ""
	for _, g := range grants {
		if (g.Subject.Kind == Namespace || g.Subject.Kind == Person && g.Subject.Name == user) && rank(g.Role) > rank(best) {
			best = g.Role
		}
	}
	return best
}

func Info(grants []sdk.AccessGrant, user, owner string) sdk.AccessInfo {
	return sdk.AccessInfo{AccessRole: Effective(grants, user, owner), NamespaceRole: Effective(grants, "", ""), Shared: len(grants) > 0}
}

func Allows(grants []sdk.AccessGrant, user, owner, minimum string) bool {
	return rank(minimum) > 0 && rank(Effective(grants, user, owner)) >= rank(minimum)
}

func (s *Service) GetRole(ctx context.Context, db *gorm.DB, user string, r Resource) (string, error) {
	if user != "" && user == r.Owner {
		return Owner, nil
	}
	grants, err := s.Grants(ctx, db, r.Kind, r.ID)
	return Effective(grants, user, r.Owner), err
}

func (s *Service) Can(ctx context.Context, db *gorm.DB, user string, r Resource, minimum string) (bool, error) {
	role, err := s.GetRole(ctx, db, user, r)
	return rank(minimum) > 0 && rank(role) >= rank(minimum), err
}

// The scope is added before filtering and pagination. Only fixed column
// identifiers supplied by the domain services are used as expressions.
func Allowed(db *gorm.DB, kind, alias, owner string, user any, minimum string) clause.Expression {
	col := func(name string) clause.Column { return clause.Column{Table: alias, Name: name} }
	subjects := clause.Eq{Column: "p.subject_type", Value: Namespace}
	var matches clause.Expression = subjects
	if user != "" {
		matches = clause.Or(subjects, clause.And(clause.Eq{Column: "p.subject_type", Value: Person}, clause.Eq{Column: "p.subject_id", Value: user}))
	}
	roles := []string{}
	for _, role := range []string{Viewer, Use, Editor} {
		if rank(minimum) > 0 && rank(role) >= rank(minimum) {
			roles = append(roles, role)
		}
	}
	sub := grantQuery(db, kind, alias).Where("p.role IN ?", roles).Where(matches)
	exists := clause.Expr{SQL: "EXISTS (?)", Vars: []any{sub}}
	if user == "" || owner == "" {
		return exists
	}
	return clause.Or(clause.Eq{Column: col(owner), Value: user}, exists)
}

func (s *Service) Scope(ctx context.Context, u sdk.User, kind, alias, owner, minimum string) func(*gorm.DB) *gorm.DB {
	return func(db *gorm.DB) *gorm.DB {
		db = db.Where(clause.Eq{Column: clause.Column{Table: alias, Name: scopeColumn(kind)}, Value: workspace.ID(ctx)})
		if u.IsAdmin() {
			return db
		}
		return db.Where(Allowed(db, kind, alias, owner, u.ID, minimum))
	}
}

func grantQuery(db *gorm.DB, kind, alias string) *gorm.DB {
	key := "id"
	if kind == Page {
		key = "name"
	}
	return db.Session(&gorm.Session{NewDB: true}).Table("resource_permissions p").Select("1").
		Where("p.resource_type=? AND p.workspace_id=? AND p.resource_id=?", kind, clause.Column{Table: alias, Name: scopeColumn(kind)}, clause.Column{Table: alias, Name: key})
}

// A grant to a single member counts as sharing. The namespace filter is
// narrower and matches resources every member can use.
func AccessFilter(db *gorm.DB, kind, alias, value string) clause.Expression {
	if value == "namespace" {
		return Allowed(db, kind, alias, "", "", Use)
	}
	shared := clause.Expr{SQL: "EXISTS (?)", Vars: []any{grantQuery(db, kind, alias)}}
	if value == "shared" {
		return shared
	}
	return clause.Not(shared)
}

func scopeColumn(kind string) string {
	if kind == Node {
		return "namespace"
	}
	return "workspace_id"
}
