package identity

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/clientcredentials"
	"golang.org/x/oauth2/jwt"
)

// Group is a group of an IdP with its active users.
type Group struct {
	ID      string // at the IdP
	Name    string
	Members []string // user subjects, the same IDs logins give
}

// Person is a user of an IdP, as the directory lists it.
type Person struct {
	ID     string // the same as User.Subject
	Email  string // lower case
	Name   string
	Active bool // false when blocked or suspended
}

// Directory reads users and groups of an IdP in the background: Microsoft
// Graph for Entra ID, the Admin SDK Directory API for Google Workspace.
type Directory interface {
	// Groups returns all groups. It returns everything or an error.
	Groups(ctx context.Context) ([]Group, error)
	// People returns all users. It returns everything or an error: a user
	// missing from the answer is gone.
	People(ctx context.Context) ([]Person, error)
}

// ErrNoDirectory means this IdP has nothing to sync: its groups come with the
// login, or the admin did not give the key for it.
var ErrNoDirectory = errors.New("identity: no directory to sync")

// Syncs is true when NewDirectory can work with this config.
func (c Config) Syncs() bool {
	return c.Kind == KindEntra || c.Kind == KindGoogle && len(c.ServiceAccount) > 0 && c.AdminEmail != ""
}

// NewDirectory returns the directory of the IdP. ctx limits all its calls.
func NewDirectory(ctx context.Context, cfg Config) (Directory, error) {
	if !cfg.Syncs() {
		return nil, ErrNoDirectory
	}
	if cfg.Kind == KindEntra {
		base := "https://graph.microsoft.com"
		signIn := "https://login.microsoftonline.com/" + cfg.TenantID + "/oauth2/v2.0/token"
		if cfg.Issuer != "" { // tests
			base, signIn = cfg.Issuer, cfg.Issuer+"/token"
		}
		cc := clientcredentials.Config{ClientID: cfg.ClientID, ClientSecret: cfg.ClientSecret, TokenURL: signIn,
			Scopes: []string{"https://graph.microsoft.com/.default"}}
		return &entraDirectory{api{client: cc.Client(ctx), base: base}}, nil
	}
	key, err := parseServiceAccount(cfg.ServiceAccount)
	if err != nil {
		return nil, err
	}
	// The token address is fixed: a key file must not choose where we send it.
	base, signIn := "https://admin.googleapis.com", "https://oauth2.googleapis.com/token"
	if cfg.Issuer != "" { // tests
		base, signIn = cfg.Issuer, cfg.Issuer+"/token"
	}
	const scope = "https://www.googleapis.com/auth/admin.directory."
	conf := jwt.Config{Email: key.ClientEmail, PrivateKey: []byte(key.PrivateKey), PrivateKeyID: key.PrivateKeyID,
		Subject: cfg.AdminEmail, TokenURL: signIn,
		Scopes: []string{scope + "group.readonly", scope + "group.member.readonly", scope + "user.readonly"}}
	return &googleDirectory{api{client: conf.Client(ctx), base: base}}, nil
}

type serviceAccount struct {
	ClientEmail  string `json:"client_email"`
	PrivateKey   string `json:"private_key"`
	PrivateKeyID string `json:"private_key_id"`
}

func parseServiceAccount(data []byte) (serviceAccount, error) {
	var key serviceAccount
	if err := json.Unmarshal(data, &key); err != nil || key.ClientEmail == "" || key.PrivateKey == "" {
		return serviceAccount{}, errors.New("identity: not a service account key file")
	}
	return key, nil
}

// CheckServiceAccount refuses text that is not a Google service account key.
func CheckServiceAccount(data []byte) error {
	_, err := parseServiceAccount(data)
	return err
}

// StatusError is an answer of a directory API that is not OK.
type StatusError struct {
	Status int
	Body   string // for the log only
}

func (e *StatusError) Error() string { return fmt.Sprintf("status %d: %s", e.Status, e.Body) }

// Refused is true when the IdP did not give a token for our credentials.
func Refused(err error) bool {
	var retrieve *oauth2.RetrieveError
	return errors.As(err, &retrieve)
}

type api struct {
	client *http.Client
	base   string
}

const maxResponse = 20 << 20

func (a api) get(ctx context.Context, address string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return err
	}
	res, err := a.client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close() //nolint:errcheck // nothing to do if closing a read body fails
	if res.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(res.Body, 500)) // only to explain the status
		return &StatusError{Status: res.StatusCode, Body: string(body)}
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, maxResponse)).Decode(out); err != nil {
		return fmt.Errorf("read answer of %s: %w", req.URL.Path, err)
	}
	return nil
}

// shortcut: every group of the tenant is read, with one call each. Add a group
// filter when a company has thousands of groups.
type entraDirectory struct{ api }

type graphPage struct {
	Value []struct {
		Type           string `json:"@odata.type"`
		ID             string `json:"id"`
		DisplayName    string `json:"displayName"`
		AccountEnabled *bool  `json:"accountEnabled"`
		Mail           string `json:"mail"`
		UPN            string `json:"userPrincipalName"`
	} `json:"value"`
	Next string `json:"@odata.nextLink"`
}

// pages calls add for every page, following the links of Graph.
func (d *entraDirectory) pages(ctx context.Context, path string, add func(graphPage)) error {
	address := d.base + path
	for address != "" {
		var page graphPage
		if err := d.get(ctx, address, &page); err != nil {
			return err
		}
		add(page)
		address = page.Next
		if address != "" && !strings.HasPrefix(address, d.base+"/") {
			return errors.New("identity: the next page is on another server") // the token stays here
		}
	}
	return nil
}

func (d *entraDirectory) Groups(ctx context.Context) ([]Group, error) {
	var groups []Group
	err := d.pages(ctx, "/v1.0/groups?$select=id,displayName&$top=999", func(p graphPage) {
		for _, g := range p.Value {
			groups = append(groups, Group{ID: g.ID, Name: g.DisplayName, Members: []string{}})
		}
	})
	if err != nil {
		return nil, fmt.Errorf("list groups: %w", err)
	}
	for i := range groups {
		// transitive: members of nested groups count too.
		path := "/v1.0/groups/" + url.PathEscape(groups[i].ID) + "/transitiveMembers?$select=id,accountEnabled&$top=999"
		err := d.pages(ctx, path, func(p graphPage) {
			for _, m := range p.Value {
				if m.Type == "#microsoft.graph.user" && (m.AccountEnabled == nil || *m.AccountEnabled) {
					groups[i].Members = append(groups[i].Members, m.ID)
				}
			}
		})
		if err != nil {
			return nil, fmt.Errorf("list members of group %s: %w", groups[i].ID, err)
		}
	}
	return groups, nil
}

func (d *entraDirectory) People(ctx context.Context) ([]Person, error) {
	people := []Person{}
	err := d.pages(ctx, "/v1.0/users?$select=id,displayName,mail,userPrincipalName,accountEnabled&$top=999", func(p graphPage) {
		for _, u := range p.Value {
			email := u.Mail
			if email == "" {
				email = u.UPN // the same fallback as the login
			}
			people = append(people, Person{ID: u.ID, Email: strings.ToLower(email), Name: u.DisplayName,
				Active: u.AccountEnabled == nil || *u.AccountEnabled})
		}
	})
	if err != nil {
		return nil, fmt.Errorf("list users: %w", err)
	}
	return people, nil
}

type googleDirectory struct{ api }

type googlePage struct {
	Groups []struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"groups"`
	Members []struct {
		ID     string `json:"id"`
		Type   string `json:"type"`
		Status string `json:"status"`
	} `json:"members"`
	Users []struct {
		ID           string `json:"id"`
		PrimaryEmail string `json:"primaryEmail"`
		Name         struct {
			FullName string `json:"fullName"`
		} `json:"name"`
		Suspended bool `json:"suspended"`
		Archived  bool `json:"archived"`
	} `json:"users"`
	Next string `json:"nextPageToken"`
}

func (d *googleDirectory) pages(ctx context.Context, path string, query url.Values, add func(googlePage)) error {
	query.Set("maxResults", "200")
	for {
		var page googlePage
		if err := d.get(ctx, d.base+path+"?"+query.Encode(), &page); err != nil {
			return err
		}
		add(page)
		if page.Next == "" {
			return nil
		}
		query.Set("pageToken", page.Next)
	}
}

func (d *googleDirectory) Groups(ctx context.Context) ([]Group, error) {
	var groups []Group
	err := d.pages(ctx, "/admin/directory/v1/groups", url.Values{"customer": {"my_customer"}}, func(p googlePage) {
		for _, g := range p.Groups {
			groups = append(groups, Group{ID: g.ID, Name: g.Name, Members: []string{}})
		}
	})
	if err != nil {
		return nil, fmt.Errorf("list groups: %w", err)
	}
	for i := range groups {
		path := "/admin/directory/v1/groups/" + url.PathEscape(groups[i].ID) + "/members"
		err := d.pages(ctx, path, url.Values{"includeDerivedMembership": {"true"}}, func(p googlePage) {
			for _, m := range p.Members {
				if m.Type == "USER" && m.Status != "SUSPENDED" {
					groups[i].Members = append(groups[i].Members, m.ID)
				}
			}
		})
		if err != nil {
			return nil, fmt.Errorf("list members of group %s: %w", groups[i].ID, err)
		}
	}
	return groups, nil
}

func (d *googleDirectory) People(ctx context.Context) ([]Person, error) {
	people := []Person{}
	err := d.pages(ctx, "/admin/directory/v1/users", url.Values{"customer": {"my_customer"}}, func(p googlePage) {
		for _, u := range p.Users {
			people = append(people, Person{ID: u.ID, Email: strings.ToLower(u.PrimaryEmail), Name: u.Name.FullName,
				Active: !u.Suspended && !u.Archived})
		}
	})
	if err != nil {
		return nil, fmt.Errorf("list users: %w", err)
	}
	return people, nil
}
