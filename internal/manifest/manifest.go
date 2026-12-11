// Package manifest manages organization manifests used by the `my` CLI.
package manifest

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	pathpkg "path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/fluxinc/my-cli/internal/access"
)

const (
	registryVersion                = 1
	appDir                         = "my-cli"
	manifestFile                   = "manifest.json"
	ReservedPolicyAcceptanceDomain = "policy-acceptances"
	policySummaryMaxCharacters     = 240
	policyTopicMaxCharacters       = 80
	policyTopicsMaxItems           = 32
)

// Registry records configured organization manifests on this machine.
type Registry struct {
	Version         int    `json:"version"`
	DefaultManifest string `json:"default_manifest,omitempty"`
	Manifests       []Ref  `json:"manifests"`
}

// Ref points at one configured organization manifest repository.
type Ref struct {
	Name      string `json:"name"`
	GitURL    string `json:"git_url"`
	LocalPath string `json:"local_path"`
}

// SyncResult describes one manifest sync action.
type SyncResult struct {
	Name      string `json:"name"`
	GitURL    string `json:"git_url"`
	LocalPath string `json:"local_path"`
	Status    string `json:"status"`
	Changed   bool   `json:"changed,omitempty"`
	Fetched   bool   `json:"fetched,omitempty"`
	Message   string `json:"message,omitempty"`
	Error     string `json:"error,omitempty"`
}

// ValidationResult is a machine-readable manifest validation report.
type ValidationResult struct {
	Path     string   `json:"path"`
	Errors   []string `json:"errors,omitempty"`
	Warnings []string `json:"warnings,omitempty"`
	// RequiresMyVersion is set when the manifest's min_my_version is newer
	// than the running my; it is then the only error reported.
	RequiresMyVersion string `json:"requires_my_version,omitempty"`
}

// Document is the organization manifest.json schema consumed by the CLI.
type Document struct {
	ManifestVersion           int                    `json:"manifest_version"`
	MinMyVersion              string                 `json:"min_my_version,omitempty"`
	Organization              Organization           `json:"organization"`
	AllowedExternalNamespaces []string               `json:"allowed_external_namespaces,omitempty"`
	Umbrella                  Umbrella               `json:"umbrella,omitzero"`
	AgentGuidance             AgentGuidance          `json:"agent_guidance,omitzero"`
	Sync                      SyncPolicy             `json:"sync,omitzero"`
	Skills                    []Skill                `json:"skills,omitempty"`
	Mounts                    []Mount                `json:"mounts,omitempty"`
	DataBindings              map[string]DataBinding `json:"data_bindings,omitempty"`
	Workspaces                []Workspace            `json:"workspaces,omitempty"`
	Tools                     []Tool                 `json:"tools,omitempty"`
	Services                  []Service              `json:"services,omitempty"`
	Roles                     []Role                 `json:"roles,omitempty"`
	Profiles                  []Profile              `json:"profiles,omitempty"`
	Contract                  []string               `json:"contract,omitempty"`
	ContractSource            string                 `json:"contract_source,omitempty"`
	ContractFile              string                 `json:"contract_file,omitempty"`
	ContractReview            ContractReview         `json:"contract_review,omitzero"`
	Governance                Governance             `json:"governance,omitzero"`
}

// ContractReview opts into advisory review. It never changes edit authority.
type ContractReview struct {
	Enabled        bool    `json:"enabled,omitempty"`
	Harness        string  `json:"harness,omitempty"`
	Model          string  `json:"model,omitempty"`
	TimeoutSeconds int     `json:"timeout_seconds,omitempty"`
	MaxBudgetUSD   float64 `json:"max_budget_usd,omitempty"`
}

// Governance declares machine-enforced organization policy. Contract remains
// the lightweight list of agent obligations; Governance binds versioned policy
// documents, provider-backed administrator authority, acceptance evidence, and
// protected content paths.
type Governance struct {
	Authorization GovernanceAuthorization `json:"authorization,omitzero"`
	Access        GovernanceAccess        `json:"access,omitzero"`
	Policies      []Policy                `json:"policies,omitempty"`
	Attestations  AttestationStore        `json:"attestations,omitzero"`
	RecordDomains []RecordDomain          `json:"record_domains,omitempty"`
	ChangeRecords []ChangeRecordRule      `json:"change_record_rules,omitempty"`
	Protections   []Protection            `json:"protections,omitempty"`
}

// GovernanceAuthorization names the external authority used for administrator
// decisions. The first implementation supports GitHub repository permissions.
type GovernanceAuthorization struct {
	Provider           string `json:"provider,omitempty"`
	ManifestRepository string `json:"manifest_repository,omitempty"`
	AdminPermission    string `json:"admin_permission,omitempty"`
}

// GovernanceAccess controls freshness and revocation monitoring. Durations use
// Go duration syntax (for example 15m or 24h).
type GovernanceAccess struct {
	PositiveTTL             string `json:"positive_ttl,omitempty"`
	CheckInterval           string `json:"check_interval,omitempty"`
	RevocationConfirmations int    `json:"revocation_confirmations,omitempty"`
	ConfirmationInterval    string `json:"confirmation_interval,omitempty"`
	QuarantineRetention     string `json:"quarantine_retention,omitempty"`
}

// Policy is one versioned human-readable policy document. SHA256 binds an
// acceptance to the exact bytes the operator reviewed.
type Policy struct {
	ID         string   `json:"id"`
	Title      string   `json:"title"`
	Mount      string   `json:"mount"`
	Path       string   `json:"path"`
	Version    string   `json:"version"`
	SHA256     string   `json:"sha256"`
	Acceptance string   `json:"acceptance"`
	Summary    string   `json:"summary,omitempty"`
	Topics     []string `json:"topics,omitempty"`
	Roles      []string `json:"roles,omitempty"`
}

// AttestationStore identifies the append-only policy acceptance ledger.
type AttestationStore struct {
	Mount    string `json:"mount,omitempty"`
	Path     string `json:"path,omitempty"`
	Identity string `json:"identity,omitempty"`
}

// Protection applies a retention invariant to paths in one mount.
type Protection struct {
	Mount         string   `json:"mount"`
	Paths         []string `json:"paths"`
	Mode          string   `json:"mode"`
	AdminOverride bool     `json:"admin_override,omitempty"`
}

// RecordDomain routes one generic additive record class to a path in an
// existing mount. Retention is enforced as an implicit path protection;
// review authority remains in GitHub CODEOWNERS/rulesets, never local roles.
type RecordDomain struct {
	ID            string `json:"id"`
	Title         string `json:"title"`
	Mount         string `json:"mount"`
	Path          string `json:"path"`
	Retention     string `json:"retention"`
	AdminOverride bool   `json:"admin_override,omitempty"`
	Review        string `json:"review"`
	Publish       string `json:"publish"`
}

// ChangeRecordRule requires governed changes on one source surface to link to
// a merged record in an existing record domain. Empty Paths covers the entire
// source mount; otherwise any changed path under a listed prefix activates the
// rule. The manifest control plane is named by the reserved mount @manifest.
type ChangeRecordRule struct {
	Mount        string   `json:"mount"`
	Paths        []string `json:"paths,omitempty"`
	RecordDomain string   `json:"record_domain"`
}

// DataBinding maps one stable business data type to the mount or service that
// backs it. The referenced surface owns storage and access control. Guidance
// lists optional domain-notes markdown fragments (paths relative to the
// manifest root) rendered into AGENTS.md under a labeled, source-attributed
// "## Domain Notes: <data type>" section, separate from the org contract.
//
// Surfaces names several surfaces in order, for a data type that is partly
// served by a service and partly kept in a mount (records not yet moved).
// A binding sets Surface or Surfaces, never both.
//
// FieldAliases maps the data type's own field names (for example fleet's
// device) to the bound service's names, for writes through the service.
type DataBinding struct {
	Surface      string            `json:"surface,omitempty"`
	Surfaces     []string          `json:"surfaces,omitempty"`
	Guidance     []string          `json:"guidance,omitempty"`
	FieldAliases map[string]string `json:"field_aliases,omitempty"`
}

// SurfaceRefs returns the binding's surfaces in order.
func (b DataBinding) SurfaceRefs() []string {
	if len(b.Surfaces) != 0 {
		return b.Surfaces
	}
	if b.Surface != "" {
		return []string{b.Surface}
	}
	return nil
}

// Organization identifies the organization owning this manifest.
type Organization struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Skill describes one skill source in a manifest.
type Skill struct {
	ID           string   `json:"id"`
	InstallSlug  string   `json:"install_slug"`
	Path         string   `json:"path,omitempty"`
	Source       Source   `json:"source,omitzero"`
	Capabilities []string `json:"capabilities,omitempty"`
	Requires     []string `json:"requires,omitempty"`
}

// Source describes non-manifest-repo skill sources such as tool-provided skills.
type Source struct {
	Type string `json:"type,omitempty"`
	Tool string `json:"tool,omitempty"`
}

// Umbrella describes the local organization workspace envelope.
type Umbrella struct {
	RecommendedPath string `json:"recommended_path,omitempty"`
}

// AgentGuidance describes manifest-owned additions to generated workspace
// AGENTS.md files.
type AgentGuidance struct {
	Paths []string `json:"paths,omitempty"`
}

// SyncPolicy controls workspace-wide sync behavior.
type SyncPolicy struct {
	PublishPolicy          string `json:"publish_policy,omitempty"`
	WorkspaceCheckInterval string `json:"workspace_check_interval,omitempty"`
	PullRequestAutoMerge   bool   `json:"pull_request_auto_merge,omitempty"`
}

// Mount describes one content source that can be cloned into an umbrella.
type Mount struct {
	ID           string   `json:"id"`
	Kind         string   `json:"kind"`
	GitURL       string   `json:"git_url"`
	Mode         string   `json:"mode"`
	IncludePaths []string `json:"include_paths,omitempty"`
}

// MountModeRole marks a role-only mount: it is materialized only when a
// selected role names it in its mounts list, and is excluded from unscoped
// umbrella setup, sync, launch scope, and compile projection.
const MountModeRole = "role"

// RoleOnlyMount reports whether a mount is visible only through a role.
func RoleOnlyMount(m Mount) bool {
	return m.Mode == MountModeRole
}

// MountInRoleScope reports whether a mount is in scope for the given role ID.
// An empty role ID means no role is selected. Non-role mounts are always in
// scope; role-only mounts are in scope only when the selected role names them.
func MountInRoleScope(doc Document, m Mount, roleID string) bool {
	if !RoleOnlyMount(m) {
		return true
	}
	if roleID == "" {
		return false
	}
	for _, role := range doc.Roles {
		if role.ID != roleID {
			continue
		}
		for _, id := range role.Mounts {
			if id == m.ID {
				return true
			}
		}
	}
	return false
}

// ScopedMounts returns EffectiveMounts without role-only mounts that the
// given role (empty for none) does not select.
func ScopedMounts(doc Document, roleID string) []Mount {
	all := EffectiveMounts(doc)
	out := make([]Mount, 0, len(all))
	for _, mount := range all {
		if MountInRoleScope(doc, mount, roleID) {
			out = append(out, mount)
		}
	}
	return out
}

// Product describes one catalog product: a business entity the organization
// sells or operates. Products may link to the repos that implement them; they
// are never checkouts themselves.
type Product struct {
	ID            string   `json:"id"`
	Name          string   `json:"name"`
	Description   string   `json:"description"`
	Purpose       string   `json:"purpose,omitempty"`
	Repos         []string `json:"repos,omitempty"`
	RelatedSkills []string `json:"related_skills,omitempty"`
}

// Repo describes one organization repository that can be cloned into an
// umbrella under repos/<id>.
type Repo struct {
	ID          string `json:"id"`
	GitURL      string `json:"git_url"`
	Description string `json:"description,omitempty"`
	Default     bool   `json:"default,omitempty"`
}

// Workspace describes one local knowledge workspace in a manifest.
type Workspace struct {
	ID        string `json:"id"`
	GitURL    string `json:"git_url"`
	LocalPath string `json:"local_path"`
}

// Tool describes an optional or required external tool.
type Tool struct {
	ID           string       `json:"id"`
	Mode         string       `json:"mode"`
	Purpose      string       `json:"purpose"`
	Install      ToolInstall  `json:"install,omitzero"`
	SkillInstall SkillInstall `json:"skill_install,omitzero"`
}

// ToolInstall describes operator-facing install hints for a tool.
type ToolInstall struct {
	Commands []string `json:"commands,omitempty"`
	DocsURL  string   `json:"docs_url,omitempty"`
}

// SkillInstall describes how a tool can materialize its own agent skill.
type SkillInstall struct {
	Command string   `json:"command"`
	Args    []string `json:"args,omitempty"`
}

// Service describes one callable remote surface. Secret material is always
// referenced, never stored here; access control belongs to the backing service.
type Service struct {
	ID           string            `json:"id"`
	Kind         string            `json:"kind"`
	Purpose      string            `json:"purpose"`
	DescribeRef  string            `json:"describe_ref,omitempty"`
	AuthRef      string            `json:"auth_ref"`
	AuthSetupURL string            `json:"auth_setup_url,omitempty"`
	Connection   ServiceConnection `json:"connection,omitzero"`
}

// ServiceConnection is the small MCP/server.json-shaped subset v0.18 needs
// to emit project MCP config without fetching remote descriptions.
type ServiceConnection struct {
	Type    string            `json:"type,omitempty"`
	Command string            `json:"command,omitempty"`
	Args    []string          `json:"args,omitempty"`
	Env     map[string]string `json:"env,omitempty"`
	URL     string            `json:"url,omitempty"`
	Headers map[string]string `json:"headers,omitempty"`
}

// Role describes a named local/agent loadout. It selects what the CLI materializes
// for the harness; it is not an authorization boundary.
type Role struct {
	ID            string   `json:"id"`
	Purpose       string   `json:"purpose"`
	GuidancePaths []string `json:"guidance_paths,omitempty"`
	Mounts        []string `json:"mounts,omitempty"`
	Skills        []string `json:"skills,omitempty"`
	Tools         []string `json:"tools,omitempty"`
	Services      []string `json:"services,omitempty"`
}

// Profile describes a named launch skill loadout. It selects skills for
// launch-root materialization; it is not an authorization boundary.
type Profile struct {
	ID      string   `json:"id"`
	Purpose string   `json:"purpose,omitempty"`
	Skills  []string `json:"skills,omitempty"`
}

// Runner executes external commands. Tests can replace it.
type Runner func(name string, args ...string) ([]byte, error)

// LoadRegistry reads the local manifest registry. Missing registry means empty.
func LoadRegistry(home string) (Registry, error) {
	path, err := RegistryPath(home)
	if err != nil {
		return Registry{}, err
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return Registry{Version: registryVersion}, nil
	}
	if err != nil {
		return Registry{}, err
	}
	var reg Registry
	if err := json.Unmarshal(data, &reg); err != nil {
		return Registry{}, fmt.Errorf("read manifest registry: %w", err)
	}
	reg.normalize()
	return reg, nil
}

// SaveRegistry writes the local manifest registry.
func SaveRegistry(home string, reg Registry) error {
	path, err := RegistryPath(home)
	if err != nil {
		return err
	}
	reg.normalize()
	data, err := json.MarshalIndent(reg, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}

func (reg *Registry) normalize() {
	if reg.Version == 0 {
		reg.Version = registryVersion
	}
	if len(reg.Manifests) == 0 {
		reg.DefaultManifest = ""
		return
	}
	for _, ref := range reg.Manifests {
		if ref.Name == reg.DefaultManifest {
			return
		}
	}
	reg.DefaultManifest = reg.Manifests[0].Name
}

// DefaultRef returns the configured default manifest, falling back to the first
// registered manifest for registries written before default_manifest existed.
func (reg Registry) DefaultRef() (Ref, bool) {
	if len(reg.Manifests) == 0 {
		return Ref{}, false
	}
	if reg.DefaultManifest != "" {
		for _, ref := range reg.Manifests {
			if ref.Name == reg.DefaultManifest {
				return ref, true
			}
		}
	}
	return reg.Manifests[0], true
}

// Add registers or updates one organization manifest source.
func Add(home, name, gitURL string) (Ref, error) {
	if !portableID(name) {
		return Ref{}, fmt.Errorf("manifest name %q must be lowercase kebab-case", name)
	}
	if strings.TrimSpace(gitURL) == "" {
		return Ref{}, fmt.Errorf("manifest git URL is required")
	}
	reg, err := LoadRegistry(home)
	if err != nil {
		return Ref{}, err
	}
	homeDir, err := resolveHome(home)
	if err != nil {
		return Ref{}, err
	}
	ref := Ref{
		Name:      name,
		GitURL:    gitURL,
		LocalPath: filepath.Join(cacheRoot(homeDir), "manifests", name),
	}
	for i, existing := range reg.Manifests {
		if existing.Name == name {
			if SameRemote(existing.GitURL, gitURL) && strings.TrimSpace(existing.LocalPath) != "" {
				// Re-adding the same source must not clobber a re-pointed
				// checkout (e.g. a self-hosted manifest living in its umbrella).
				ref.LocalPath = existing.LocalPath
			}
			reg.Manifests[i] = ref
			return ref, SaveRegistry(home, reg)
		}
	}
	reg.Manifests = append(reg.Manifests, ref)
	return ref, SaveRegistry(home, reg)
}

// DefaultCachePath returns the registry's default checkout location for a
// manifest name, whether or not it is registered.
func DefaultCachePath(home, name string) (string, error) {
	homeDir, err := resolveHome(home)
	if err != nil {
		return "", err
	}
	return filepath.Join(cacheRoot(homeDir), "manifests", name), nil
}

// SetLocalPath re-points a registered manifest at an existing local checkout.
func SetLocalPath(home, name, localPath string) (Ref, error) {
	if strings.TrimSpace(localPath) == "" {
		return Ref{}, fmt.Errorf("manifest local path is required")
	}
	reg, err := LoadRegistry(home)
	if err != nil {
		return Ref{}, err
	}
	for i, existing := range reg.Manifests {
		if existing.Name == name {
			reg.Manifests[i].LocalPath = localPath
			return reg.Manifests[i], SaveRegistry(home, reg)
		}
	}
	return Ref{}, fmt.Errorf("manifest %q is not registered; run my manifests add %s <git-url>", name, name)
}

// SetDefault repoints the registry's default manifest to name. Passing an empty
// name clears the override, reverting the default to the first-added manifest.
// It returns the resolved default after the change.
func SetDefault(home, name string) (Ref, error) {
	reg, err := LoadRegistry(home)
	if err != nil {
		return Ref{}, err
	}
	if name != "" {
		found := false
		for _, existing := range reg.Manifests {
			if existing.Name == name {
				found = true
				break
			}
		}
		if !found {
			return Ref{}, fmt.Errorf("manifest %q is not registered; run my manifests add %s <git-url>", name, name)
		}
	}
	reg.DefaultManifest = name
	if err := SaveRegistry(home, reg); err != nil {
		return Ref{}, err
	}
	ref, ok := reg.DefaultRef()
	if !ok {
		return Ref{}, fmt.Errorf("no registered manifests")
	}
	return ref, nil
}

// NormalizeRemote canonicalizes a git remote URL for equality checks. It
// mirrors the syncer's remote-key normalization so the two layers agree on
// which checkouts are the same repository.
func NormalizeRemote(value string) string {
	value = strings.TrimSpace(strings.ToLower(value))
	value = strings.TrimSuffix(value, ".git")
	value = strings.TrimSuffix(value, "/")
	return value
}

// SameRemote reports whether two git URLs point at the same remote.
func SameRemote(a, b string) bool {
	if strings.TrimSpace(a) == "" || strings.TrimSpace(b) == "" {
		return false
	}
	return NormalizeRemote(a) == NormalizeRemote(b)
}

// Find returns a configured manifest by name.
func Find(home, name string) (Ref, bool, error) {
	reg, err := LoadRegistry(home)
	if err != nil {
		return Ref{}, false, err
	}
	for _, ref := range reg.Manifests {
		if ref.Name == name {
			return ref, true, nil
		}
	}
	return Ref{}, false, nil
}

// Sync clones or fast-forwards configured manifest repositories.
func Sync(home string, names []string, all bool, dryRun bool, runner Runner) ([]SyncResult, error) {
	reg, err := LoadRegistry(home)
	if err != nil {
		return nil, err
	}
	if runner == nil {
		runner = execCommand
	}
	refs, err := selectedRefs(reg, names, all)
	if err != nil {
		return nil, err
	}
	results := make([]SyncResult, 0, len(refs))
	for _, ref := range refs {
		results = append(results, syncOne(ref, dryRun, runner))
	}
	return results, nil
}

// ValidateFile validates an org manifest JSON file or a directory containing it.
func ValidateFile(path string) ValidationResult {
	result := ValidationResult{Path: path}
	doc, resolved, err := LoadDocument(path)
	result.Path = resolved
	if err != nil {
		result.Errors = append(result.Errors, err.Error())
		return result
	}
	if !checkMinMyVersion(doc, &result) {
		return result
	}
	validateOrgManifest(doc, &result)
	validateContractSource(filepath.Dir(resolved), doc, &result)
	validateRepoCatalog(filepath.Dir(resolved), &result)
	validateProductCatalog(filepath.Dir(resolved), doc, &result)
	return result
}

// ValidateDocument validates an in-memory manifest document against the same
// schema rules as ValidateFile. Catalog checks run when root is not empty.
func ValidateDocument(root string, doc Document) ValidationResult {
	result := ValidationResult{Path: root}
	if !checkMinMyVersion(doc, &result) {
		return result
	}
	validateOrgManifest(doc, &result)
	validateContractSource(root, doc, &result)
	if root != "" {
		validateRepoCatalog(root, &result)
		validateProductCatalog(root, doc, &result)
	}
	return result
}

// LoadDocument reads a manifest JSON file or directory containing manifest.json.
func LoadDocument(path string) (Document, string, error) {
	info, err := os.Stat(path)
	if err != nil {
		return Document{}, path, err
	}
	if info.IsDir() {
		path = filepath.Join(path, manifestFile)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return Document{}, path, err
	}
	var doc Document
	if err := json.Unmarshal(data, &doc); err != nil {
		return Document{}, path, fmt.Errorf("invalid JSON: %w", err)
	}
	return doc, path, nil
}

// SaveDocument writes manifest.json using the canonical JSON formatting.
func SaveDocument(path string, doc Document) error {
	info, err := os.Stat(path)
	if err == nil && info.IsDir() {
		path = filepath.Join(path, manifestFile)
	} else if errors.Is(err, os.ErrNotExist) && filepath.Base(path) != manifestFile {
		path = filepath.Join(path, manifestFile)
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	data, err := EncodeDocument(doc)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}

// LoadCatalog reads catalog/products.json from a registered manifest repo.
func LoadCatalog(home, manifestName string) ([]Product, error) {
	ref, err := singleRef(home, manifestName)
	if err != nil {
		return nil, err
	}
	path := ProductCatalogPath(ref)
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return []Product{}, nil
	}
	if err != nil {
		return nil, err
	}
	var products []Product
	if err := json.Unmarshal(data, &products); err != nil {
		return nil, fmt.Errorf("read product catalog %s: invalid JSON%s: %w", path, jsonErrorOffset(err), err)
	}
	if err := detectLegacyProductGitURL(path, data); err != nil {
		return nil, err
	}
	doc, _, err := LoadDocument(ref.LocalPath)
	if err != nil {
		return nil, fmt.Errorf("load manifest for product catalog %s: %w", path, err)
	}
	repos, err := readRepoCatalog(RepoCatalogPath(ref))
	if err != nil {
		return nil, err
	}
	if err := validateProducts(path, products, manifestSkillIDs(doc), repoIDSet(repos)); err != nil {
		return nil, err
	}
	return products, nil
}

// FindProduct returns one product catalog entry by id.
func FindProduct(home, manifestName, id string) (Product, bool, error) {
	products, err := LoadCatalog(home, manifestName)
	if err != nil {
		return Product{}, false, err
	}
	for _, product := range products {
		if product.ID == id {
			return product, true, nil
		}
	}
	return Product{}, false, nil
}

// LoadRepoCatalog reads catalog/repos.json from a registered manifest repo.
func LoadRepoCatalog(home, manifestName string) ([]Repo, error) {
	ref, err := singleRef(home, manifestName)
	if err != nil {
		return nil, err
	}
	return readRepoCatalog(RepoCatalogPath(ref))
}

// FindRepo looks one repo up by id in a registered manifest's repo catalog.
func FindRepo(home, manifestName, id string) (Repo, bool, error) {
	repos, err := LoadRepoCatalog(home, manifestName)
	if err != nil {
		return Repo{}, false, err
	}
	for _, repo := range repos {
		if repo.ID == id {
			return repo, true, nil
		}
	}
	return Repo{}, false, nil
}

func readRepoCatalog(path string) ([]Repo, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return []Repo{}, nil
	}
	if err != nil {
		return nil, err
	}
	var repos []Repo
	if err := json.Unmarshal(data, &repos); err != nil {
		return nil, fmt.Errorf("read repo catalog %s: invalid JSON%s: %w", path, jsonErrorOffset(err), err)
	}
	if err := validateRepos(path, repos); err != nil {
		return nil, err
	}
	return repos, nil
}

// ManifestPath returns the expected manifest.json path for a registered ref.
func ManifestPath(ref Ref) string {
	return filepath.Join(ref.LocalPath, manifestFile)
}

// ProductCatalogPath returns the expected product catalog path for a registered ref.
func ProductCatalogPath(ref Ref) string {
	return filepath.Join(ref.LocalPath, "catalog", "products.json")
}

// RepoCatalogPath returns the expected catalog/repos.json path for a registered ref.
func RepoCatalogPath(ref Ref) string {
	return filepath.Join(ref.LocalPath, "catalog", "repos.json")
}

// EffectiveMounts returns native mounts plus legacy workspaces projected into
// mount shape for transition.
func EffectiveMounts(doc Document) []Mount {
	out := make([]Mount, 0, len(doc.Mounts)+len(doc.Workspaces))
	seen := map[string]bool{}
	for _, mount := range doc.Mounts {
		out = append(out, mount)
		seen[mount.ID] = true
	}
	for _, workspace := range doc.Workspaces {
		if seen[workspace.ID] {
			continue
		}
		out = append(out, Mount{
			ID:     workspace.ID,
			Kind:   legacyWorkspaceKind(workspace.ID),
			GitURL: workspace.GitURL,
			Mode:   "required",
		})
	}
	return out
}

func legacyWorkspaceKind(id string) string {
	if id == "handbook" {
		return "handbook"
	}
	return "repo"
}

// RegistryPath returns the path to the local manifest registry file.
func RegistryPath(home string) (string, error) {
	resolved, err := resolveHome(home)
	if err != nil {
		return "", err
	}
	return filepath.Join(resolved, ".config", appDir, "manifests.json"), nil
}

func selectedRefs(reg Registry, names []string, all bool) ([]Ref, error) {
	if all {
		if len(names) != 0 {
			return nil, fmt.Errorf("--all cannot be combined with explicit manifest names")
		}
		return reg.Manifests, nil
	}
	if len(names) == 0 {
		if ref, ok := reg.DefaultRef(); ok {
			return []Ref{ref}, nil
		}
		return nil, fmt.Errorf("no registered manifests")
	}
	byName := make(map[string]Ref, len(reg.Manifests))
	for _, ref := range reg.Manifests {
		byName[ref.Name] = ref
	}
	out := make([]Ref, 0, len(names))
	for _, name := range names {
		ref, ok := byName[name]
		if !ok {
			return nil, fmt.Errorf("manifest %q is not registered", name)
		}
		out = append(out, ref)
	}
	return out, nil
}

func singleRef(home, manifestName string) (Ref, error) {
	if manifestName != "" {
		ref, ok, err := Find(home, manifestName)
		if err != nil {
			return Ref{}, err
		}
		if !ok {
			return Ref{}, fmt.Errorf("manifest %q is not registered", manifestName)
		}
		return ref, nil
	}
	reg, err := LoadRegistry(home)
	if err != nil {
		return Ref{}, err
	}
	if len(reg.Manifests) == 0 {
		return Ref{}, fmt.Errorf("no registered manifests")
	}
	ref, ok := reg.DefaultRef()
	if !ok {
		return Ref{}, fmt.Errorf("no registered manifests")
	}
	return ref, nil
}

func syncOne(ref Ref, dryRun bool, runner Runner) SyncResult {
	res := SyncResult{Name: ref.Name, GitURL: ref.GitURL, LocalPath: ref.LocalPath}
	if _, err := os.Stat(filepath.Join(ref.LocalPath, ".git")); err == nil {
		if dryRun {
			res.Status = "dry-run"
			res.Message = fmt.Sprintf("would run git -C %s pull --ff-only", ref.LocalPath)
			return res
		}
		if _, err := runner("git", "-C", ref.LocalPath, "remote", "get-url", "origin"); err != nil {
			res.Status = "local-only"
			res.Message = "no origin remote configured; nothing to pull until the repository is published"
			return res
		}
		if _, _, err := access.RequireGitHubPermission(ref.GitURL, access.PermissionRead, access.Runner(runner)); err != nil {
			res.Status = "failed"
			res.Error = err.Error()
			return res
		}
		before, beforeErr := gitHead(ref.LocalPath, runner)
		out, err := runner("git", "-C", ref.LocalPath, "pull", "--ff-only")
		if err != nil {
			res.Status = "failed"
			res.Error = strings.TrimSpace(string(out))
			if res.Error == "" {
				res.Error = err.Error()
			}
			return res
		}
		res.Status = "synced"
		res.Fetched = true
		after, afterErr := gitHead(ref.LocalPath, runner)
		if beforeErr != nil || afterErr != nil || before != after {
			res.Changed = true
		}
		res.Message = strings.TrimSpace(string(out))
		return res
	}
	if dryRun {
		res.Status = "dry-run"
		res.Message = fmt.Sprintf("would run git clone %s %s", ref.GitURL, ref.LocalPath)
		return res
	}
	if _, _, err := access.RequireGitHubPermission(ref.GitURL, access.PermissionRead, access.Runner(runner)); err != nil {
		res.Status = "failed"
		res.Error = err.Error()
		return res
	}
	if err := os.MkdirAll(filepath.Dir(ref.LocalPath), 0o755); err != nil {
		res.Status = "failed"
		res.Error = err.Error()
		return res
	}
	out, err := runner("git", "clone", ref.GitURL, ref.LocalPath)
	if err != nil {
		res.Status = "failed"
		res.Error = strings.TrimSpace(string(out))
		if res.Error == "" {
			res.Error = err.Error()
		}
		if hint := cloneFailureHint(ref.GitURL, res.Error); hint != "" {
			res.Error += "; " + hint
		}
		return res
	}
	res.Status = "synced"
	res.Fetched = true
	res.Changed = true
	res.Message = strings.TrimSpace(string(out))
	return res
}

func gitHead(path string, runner Runner) (string, error) {
	out, err := runner("git", "-C", path, "rev-parse", "HEAD")
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

func validateOrgManifest(doc Document, result *ValidationResult) {
	if review := doc.ContractReview; review != (ContractReview{}) {
		if review.Harness != "" && review.Harness != "claude" && review.Harness != "codex" {
			result.Errors = append(result.Errors, "contract_review.harness must be claude or codex")
		}
		if review.Enabled && (review.Harness == "" || strings.TrimSpace(review.Model) == "") {
			result.Errors = append(result.Errors, "enabled contract_review requires an explicit harness and model")
		}
		if review.TimeoutSeconds < 0 || review.TimeoutSeconds > 600 {
			result.Errors = append(result.Errors, "contract_review.timeout_seconds must be 0 (default) or 1–600")
		}
		if review.MaxBudgetUSD < 0 || review.MaxBudgetUSD > 10 {
			result.Errors = append(result.Errors, "contract_review.max_budget_usd must be 0 (default) or greater than 0 up to 10")
		}
	}
	if doc.ManifestVersion <= 0 {
		result.Errors = append(result.Errors, "manifest_version must be a positive integer")
	}
	if !portableID(doc.Organization.ID) {
		result.Errors = append(result.Errors, "organization.id must be lowercase kebab-case")
	}
	allowed := map[string]bool{doc.Organization.ID: true}
	for _, ns := range doc.AllowedExternalNamespaces {
		if !portableID(ns) {
			result.Errors = append(result.Errors, fmt.Sprintf("allowed_external_namespaces contains invalid namespace %q", ns))
			continue
		}
		allowed[ns] = true
	}
	mountIDs := map[string]bool{}
	for _, m := range EffectiveMounts(doc) {
		if portableID(m.ID) {
			mountIDs[m.ID] = true
		}
	}
	tools := map[string]Tool{}
	for _, t := range doc.Tools {
		if portableID(t.ID) {
			tools[t.ID] = t
		}
	}
	serviceIDs := validateServices(doc.Services, result)
	skillIDs := manifestSkillIDs(doc)
	for _, s := range doc.Skills {
		validateSkill(s, allowed, mountIDs, tools, serviceIDs, result)
	}
	validateUmbrella(doc.Umbrella, result)
	validateAgentGuidance(doc.AgentGuidance, result)
	validateSyncPolicy(doc.Sync, result)
	for _, m := range doc.Mounts {
		validateMount(m, result)
	}
	validateDataBindings(doc.DataBindings, mountIDs, serviceIDs, result)
	for _, w := range doc.Workspaces {
		validateWorkspace(w, result)
	}
	for _, t := range doc.Tools {
		validateTool(t, result)
	}
	validateRoles(doc.Roles, mountIDs, skillIDs, tools, serviceIDs, result)
	validateRoleOnlyMounts(doc.Mounts, doc.Roles, result)
	validateProfiles(doc.Profiles, skillIDs, result)
	validateGovernance(doc.Governance, EffectiveMounts(doc), mountIDs, doc.Roles, result)
}

func validateDataBindings(bindings map[string]DataBinding, mountIDs, serviceIDs map[string]bool, result *ValidationResult) {
	keys := make([]string, 0, len(bindings))
	for dataType := range bindings {
		keys = append(keys, dataType)
	}
	sort.Strings(keys)
	for _, dataType := range keys {
		binding := bindings[dataType]
		if !ValidDataType(dataType) {
			result.Errors = append(result.Errors, fmt.Sprintf("data_bindings key %q is unsupported; supported data types are customers, fleet, meetings, support", dataType))
			continue
		}
		if binding.Surface != "" && len(binding.Surfaces) != 0 {
			result.Errors = append(result.Errors, fmt.Sprintf("data_bindings.%s sets both surface and surfaces; use one", dataType))
			continue
		}
		refs := binding.SurfaceRefs()
		if len(refs) == 0 || strings.TrimSpace(refs[0]) == "" {
			result.Errors = append(result.Errors, fmt.Sprintf("data_bindings.%s.surface is required", dataType))
			continue
		}
		seenRefs := map[string]bool{}
		services := 0
		for _, ref := range refs {
			kind, id, ok := ParseSurfaceRef(ref)
			if !ok {
				result.Errors = append(result.Errors, fmt.Sprintf("data_bindings.%s.surface %q must be mount:<id> or service:<id>", dataType, ref))
				continue
			}
			if !portableID(id) {
				result.Errors = append(result.Errors, fmt.Sprintf("data_bindings.%s.surface %s id %q must be lowercase kebab-case", dataType, kind, id))
				continue
			}
			if seenRefs[ref] {
				result.Errors = append(result.Errors, fmt.Sprintf("data_bindings.%s.surfaces lists %q twice", dataType, ref))
				continue
			}
			seenRefs[ref] = true
			switch kind {
			case "mount":
				if !mountIDs[id] {
					result.Errors = append(result.Errors, fmt.Sprintf("data_bindings.%s.surface references unknown mount %q", dataType, id))
				}
			case "service":
				services++
				if !serviceIDs[id] {
					result.Errors = append(result.Errors, fmt.Sprintf("data_bindings.%s.surface references unknown service %q", dataType, id))
				}
			}
		}
		if services > 1 {
			result.Errors = append(result.Errors, fmt.Sprintf("data_bindings.%s names %d services; at most one service may back a data type", dataType, services))
		}
		if len(binding.FieldAliases) != 0 && services == 0 {
			result.Errors = append(result.Errors, fmt.Sprintf("data_bindings.%s.field_aliases needs a service surface", dataType))
		}
		for from, to := range binding.FieldAliases {
			if strings.TrimSpace(from) == "" || strings.TrimSpace(to) == "" || strings.TrimSpace(from) != from || strings.TrimSpace(to) != to {
				result.Errors = append(result.Errors, fmt.Sprintf("data_bindings.%s.field_aliases %q: %q must be non-empty names", dataType, from, to))
			}
		}
		for i, path := range binding.Guidance {
			if !portableIncludePath(path) {
				result.Errors = append(result.Errors, fmt.Sprintf("data_bindings.%s.guidance[%d] %q must be a relative path that stays inside the manifest repo", dataType, i, path))
			}
		}
	}
}

// ValidDataType reports whether value is one of the stable operational record
// domains that can be bound to a surface.
func ValidDataType(value string) bool {
	switch value {
	case "customers", "meetings", "support", "fleet":
		return true
	default:
		return false
	}
}

// ParseSurfaceRef splits a data binding surface reference. It accepts only the
// two surface primitives my knows how to materialize: mounts and services.
func ParseSurfaceRef(value string) (kind, id string, ok bool) {
	if strings.TrimSpace(value) != value {
		return "", "", false
	}
	parts := strings.SplitN(value, ":", 2)
	if len(parts) != 2 || parts[1] == "" {
		return "", "", false
	}
	switch parts[0] {
	case "mount", "service":
		return parts[0], parts[1], true
	default:
		return "", "", false
	}
}

func validateContract(rules []string, result *ValidationResult) {
	seen := map[string]bool{}
	for i, rule := range rules {
		trimmed := strings.TrimSpace(rule)
		if trimmed == "" {
			result.Errors = append(result.Errors, fmt.Sprintf("contract entry %d must be non-empty rule text", i))
			continue
		}
		if strings.ContainsAny(trimmed, "\r\n") {
			result.Errors = append(result.Errors, fmt.Sprintf("contract entry %d must be a single-line rule", i))
			continue
		}
		if seen[trimmed] {
			result.Errors = append(result.Errors, fmt.Sprintf("contract entry %d duplicates rule %q", i, trimmed))
			continue
		}
		seen[trimmed] = true
	}
}

func validateGovernance(g Governance, mounts []Mount, mountIDs map[string]bool, roles []Role, result *ValidationResult) {
	if !GovernanceConfigured(g) {
		return
	}
	if g.Authorization.Provider != "github" {
		result.Errors = append(result.Errors, "governance.authorization.provider must be github")
	}
	if !validGitHubRepository(g.Authorization.ManifestRepository) {
		result.Errors = append(result.Errors, "governance.authorization.manifest_repository must be owner/repository")
	}
	if g.Authorization.AdminPermission != "admin" {
		result.Errors = append(result.Errors, "governance.authorization.admin_permission must be admin")
	}
	validateGovernanceAccess(g.Access, result)

	roleIDs := map[string]bool{}
	for _, role := range roles {
		roleIDs[role.ID] = true
	}
	seenPolicies := map[string]bool{}
	requiresAcceptance := false
	for i, policy := range g.Policies {
		prefix := fmt.Sprintf("governance.policies[%d]", i)
		if !portableID(policy.ID) {
			result.Errors = append(result.Errors, prefix+".id must be lowercase kebab-case")
		} else if seenPolicies[policy.ID] {
			result.Errors = append(result.Errors, fmt.Sprintf("duplicate governance policy id %q", policy.ID))
		}
		seenPolicies[policy.ID] = true
		if strings.TrimSpace(policy.Title) == "" {
			result.Errors = append(result.Errors, prefix+".title is required")
		}
		if !mountIDs[policy.Mount] {
			result.Errors = append(result.Errors, fmt.Sprintf("%s.mount references unknown mount %q", prefix, policy.Mount))
		}
		if !portableIncludePath(policy.Path) {
			result.Errors = append(result.Errors, prefix+".path must be a relative path that stays inside the mount")
		}
		if strings.TrimSpace(policy.Version) == "" || strings.TrimSpace(policy.Version) != policy.Version {
			result.Errors = append(result.Errors, prefix+".version is required and must not have surrounding whitespace")
		}
		if !validSHA256(policy.SHA256) {
			result.Errors = append(result.Errors, prefix+".sha256 must be sha256: followed by 64 lowercase hexadecimal characters")
		}
		if policy.Acceptance != "required" && policy.Acceptance != "optional" {
			result.Errors = append(result.Errors, prefix+".acceptance must be required or optional")
		}
		if policy.Summary != "" {
			if strings.TrimSpace(policy.Summary) != policy.Summary {
				result.Errors = append(result.Errors, prefix+".summary must not have surrounding whitespace")
			}
			if strings.ContainsAny(policy.Summary, "\r\n") {
				result.Errors = append(result.Errors, prefix+".summary must be one line")
			}
			if len([]rune(policy.Summary)) > policySummaryMaxCharacters {
				result.Errors = append(result.Errors, fmt.Sprintf("%s.summary must be at most %d characters", prefix, policySummaryMaxCharacters))
			}
		}
		if len(policy.Topics) > policyTopicsMaxItems {
			result.Errors = append(result.Errors, fmt.Sprintf("%s.topics must contain at most %d entries", prefix, policyTopicsMaxItems))
		}
		seenTopics := map[string]bool{}
		for topicIndex, topic := range policy.Topics {
			topicPrefix := fmt.Sprintf("%s.topics[%d]", prefix, topicIndex)
			if strings.TrimSpace(topic) == "" {
				result.Errors = append(result.Errors, topicPrefix+" must be non-empty")
				continue
			}
			if strings.TrimSpace(topic) != topic {
				result.Errors = append(result.Errors, topicPrefix+" must not have surrounding whitespace")
			}
			if strings.ContainsAny(topic, "\r\n") {
				result.Errors = append(result.Errors, topicPrefix+" must be one line")
			}
			if len([]rune(topic)) > policyTopicMaxCharacters {
				result.Errors = append(result.Errors, fmt.Sprintf("%s must be at most %d characters", topicPrefix, policyTopicMaxCharacters))
			}
			if seenTopics[topic] {
				result.Errors = append(result.Errors, fmt.Sprintf("%s.topics duplicates %q", prefix, topic))
			}
			seenTopics[topic] = true
		}
		if policy.Acceptance == "required" {
			requiresAcceptance = true
		}
		seenRoles := map[string]bool{}
		for _, roleID := range policy.Roles {
			if seenRoles[roleID] {
				result.Errors = append(result.Errors, fmt.Sprintf("%s.roles duplicates %q", prefix, roleID))
				continue
			}
			seenRoles[roleID] = true
			if !roleIDs[roleID] {
				result.Errors = append(result.Errors, fmt.Sprintf("%s.roles references unknown role %q", prefix, roleID))
			}
		}
	}

	if g.Attestations.Mount != "" || g.Attestations.Path != "" || g.Attestations.Identity != "" || requiresAcceptance {
		if !mountIDs[g.Attestations.Mount] {
			result.Errors = append(result.Errors, fmt.Sprintf("governance.attestations.mount references unknown mount %q", g.Attestations.Mount))
		}
		if !portableIncludePath(g.Attestations.Path) {
			result.Errors = append(result.Errors, "governance.attestations.path must be a relative path that stays inside the mount")
		}
		if g.Attestations.Identity != "github" {
			result.Errors = append(result.Errors, "governance.attestations.identity must be github")
		}
	}

	seenProtections := map[string]bool{}
	seenDomains := map[string]bool{}
	mountPaths := map[string][]string{}
	for _, mount := range mounts {
		mountPaths[mount.ID] = mount.IncludePaths
	}
	for i, domain := range g.RecordDomains {
		prefix := fmt.Sprintf("governance.record_domains[%d]", i)
		if !portableID(domain.ID) {
			result.Errors = append(result.Errors, prefix+".id must be lowercase kebab-case")
		} else if domain.ID == ReservedPolicyAcceptanceDomain {
			result.Errors = append(result.Errors, prefix+".id is reserved for policy acceptances")
		} else if seenDomains[domain.ID] {
			result.Errors = append(result.Errors, fmt.Sprintf("duplicate governance record domain id %q", domain.ID))
		}
		seenDomains[domain.ID] = true
		if strings.TrimSpace(domain.Title) == "" {
			result.Errors = append(result.Errors, prefix+".title is required")
		}
		if !mountIDs[domain.Mount] {
			result.Errors = append(result.Errors, fmt.Sprintf("%s.mount references unknown mount %q", prefix, domain.Mount))
		}
		if !portableIncludePath(domain.Path) {
			result.Errors = append(result.Errors, prefix+".path must be a relative path that stays inside the mount")
		} else if includes := mountPaths[domain.Mount]; len(includes) != 0 && !pathCoveredByAny(domain.Path, includes) {
			result.Errors = append(result.Errors, fmt.Sprintf("%s.path %q is outside mount %q include_paths", prefix, domain.Path, domain.Mount))
		}
		if domain.Mount == g.Attestations.Mount && portableIncludePath(domain.Path) && portableIncludePath(g.Attestations.Path) &&
			(pathIncludes(domain.Path, g.Attestations.Path) || pathIncludes(g.Attestations.Path, domain.Path)) {
			result.Errors = append(result.Errors, fmt.Sprintf("%s.path overlaps the reserved attestation path %q", prefix, g.Attestations.Path))
		}
		if domain.Retention != "no-delete" && domain.Retention != "append-only" {
			result.Errors = append(result.Errors, prefix+".retention must be no-delete or append-only")
		}
		if domain.Retention == "append-only" && domain.AdminOverride {
			result.Errors = append(result.Errors, prefix+".admin_override must be false for append-only records")
		}
		if domain.Review != "standard" && domain.Review != "codeowner" {
			result.Errors = append(result.Errors, prefix+".review must be standard or codeowner")
		}
		if domain.Publish != "auto-pr" && domain.Publish != "manual-pr" {
			result.Errors = append(result.Errors, prefix+".publish must be auto-pr or manual-pr")
		}
		for j := 0; j < i; j++ {
			other := g.RecordDomains[j]
			if domain.Mount == other.Mount && (pathIncludes(domain.Path, other.Path) || pathIncludes(other.Path, domain.Path)) {
				result.Errors = append(result.Errors, fmt.Sprintf("governance record domain paths overlap in mount %q: %q and %q", domain.Mount, other.Path, domain.Path))
			}
		}
		if portableIncludePath(domain.Path) {
			seenProtections[domain.Mount+"\x00"+domain.Path] = true
		}
	}
	domainsByID := map[string]RecordDomain{}
	for _, domain := range g.RecordDomains {
		domainsByID[domain.ID] = domain
	}
	seenChangeRules := map[string]bool{}
	changeRecordMounts := map[string]string{}
	for i, rule := range g.ChangeRecords {
		prefix := fmt.Sprintf("governance.change_record_rules[%d]", i)
		if rule.Mount != "@manifest" && !mountIDs[rule.Mount] {
			result.Errors = append(result.Errors, fmt.Sprintf("%s.mount references unknown mount %q", prefix, rule.Mount))
		}
		domain, domainOK := domainsByID[rule.RecordDomain]
		if !domainOK {
			result.Errors = append(result.Errors, fmt.Sprintf("%s.record_domain references unknown domain %q", prefix, rule.RecordDomain))
		} else if previous := changeRecordMounts[rule.Mount]; previous != "" && previous != domain.Mount {
			result.Errors = append(result.Errors, fmt.Sprintf("%s.record_domain must use record mount %q already selected for source mount %q", prefix, previous, rule.Mount))
		} else {
			changeRecordMounts[rule.Mount] = domain.Mount
		}
		key := rule.Mount + "\x00" + rule.RecordDomain
		if seenChangeRules[key] {
			result.Errors = append(result.Errors, fmt.Sprintf("duplicate governance change-record rule for mount %q and domain %q", rule.Mount, rule.RecordDomain))
		}
		seenChangeRules[key] = true
		for _, path := range rule.Paths {
			if !portableIncludePath(path) {
				result.Errors = append(result.Errors, fmt.Sprintf("%s.paths entry %q must be a relative path that stays inside the mount", prefix, path))
				continue
			}
			if domainOK && rule.Mount == domain.Mount && (pathIncludes(path, domain.Path) || pathIncludes(domain.Path, path)) {
				result.Errors = append(result.Errors, fmt.Sprintf("%s.paths entry %q overlaps its record domain path %q", prefix, path, domain.Path))
			}
		}
		if domainOK && rule.Mount == domain.Mount && len(rule.Paths) == 0 {
			result.Errors = append(result.Errors, fmt.Sprintf("%s.paths is required when source and record domain share mount %q", prefix, rule.Mount))
		}
	}
	attestationsAppendOnly := false
	for i, protection := range g.Protections {
		prefix := fmt.Sprintf("governance.protections[%d]", i)
		if !mountIDs[protection.Mount] {
			result.Errors = append(result.Errors, fmt.Sprintf("%s.mount references unknown mount %q", prefix, protection.Mount))
		}
		if protection.Mode != "no-delete" && protection.Mode != "append-only" {
			result.Errors = append(result.Errors, prefix+".mode must be no-delete or append-only")
		}
		if len(protection.Paths) == 0 {
			result.Errors = append(result.Errors, prefix+".paths must contain at least one path")
		}
		for _, protectedPath := range protection.Paths {
			if !portableIncludePath(protectedPath) {
				result.Errors = append(result.Errors, fmt.Sprintf("%s.paths entry %q must be a relative path that stays inside the mount", prefix, protectedPath))
				continue
			}
			key := protection.Mount + "\x00" + protectedPath
			if seenProtections[key] {
				result.Errors = append(result.Errors, fmt.Sprintf("duplicate governance protection for mount %q path %q", protection.Mount, protectedPath))
			}
			seenProtections[key] = true
			if protection.Mount == g.Attestations.Mount && protection.Mode == "append-only" && !protection.AdminOverride && pathIncludes(protectedPath, g.Attestations.Path) {
				attestationsAppendOnly = true
			}
		}
	}
	if requiresAcceptance && !attestationsAppendOnly {
		result.Errors = append(result.Errors, "required governance policies need an append-only protection covering governance.attestations.path with admin_override disabled")
	}
}

func pathCoveredByAny(path string, prefixes []string) bool {
	for _, prefix := range prefixes {
		if pathIncludes(prefix, path) {
			return true
		}
	}
	return false
}

// GovernanceConfigured reports whether a manifest has opted in to governed
// behavior. Zero-value governance preserves all legacy behavior.
func GovernanceConfigured(g Governance) bool {
	return g.Authorization.Provider != "" ||
		g.Authorization.ManifestRepository != "" ||
		g.Authorization.AdminPermission != "" ||
		g.Access.PositiveTTL != "" ||
		g.Access.CheckInterval != "" ||
		g.Access.RevocationConfirmations != 0 ||
		g.Access.ConfirmationInterval != "" ||
		g.Access.QuarantineRetention != "" ||
		len(g.Policies) != 0 ||
		len(g.RecordDomains) != 0 ||
		g.Attestations.Mount != "" ||
		g.Attestations.Path != "" ||
		g.Attestations.Identity != "" ||
		len(g.Protections) != 0
}

// GovernanceProtections returns explicit protections plus the implicit
// retention protection declared by every generic record domain.
func GovernanceProtections(g Governance) []Protection {
	out := append([]Protection(nil), g.Protections...)
	for _, domain := range g.RecordDomains {
		out = append(out, Protection{
			Mount: domain.Mount, Paths: []string{domain.Path}, Mode: domain.Retention,
			AdminOverride: domain.AdminOverride,
		})
	}
	return out
}

func validateGovernanceAccess(access GovernanceAccess, result *ValidationResult) {
	for name, value := range map[string]string{
		"positive_ttl":          access.PositiveTTL,
		"check_interval":        access.CheckInterval,
		"confirmation_interval": access.ConfirmationInterval,
		"quarantine_retention":  access.QuarantineRetention,
	} {
		if value == "" {
			continue
		}
		duration, err := time.ParseDuration(value)
		if err != nil || duration <= 0 {
			result.Errors = append(result.Errors, fmt.Sprintf("governance.access.%s must be a positive duration", name))
		}
	}
	if access.RevocationConfirmations != 0 && access.RevocationConfirmations < 2 {
		result.Errors = append(result.Errors, "governance.access.revocation_confirmations must be at least 2 when set")
	}
}

func validGitHubRepository(value string) bool {
	if strings.TrimSpace(value) != value || strings.HasSuffix(value, ".git") {
		return false
	}
	parts := strings.Split(value, "/")
	if len(parts) != 2 {
		return false
	}
	for _, part := range parts {
		if part == "" || part == "." || part == ".." {
			return false
		}
		for _, r := range part {
			if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '.' || r == '_' || r == '-' {
				continue
			}
			return false
		}
	}
	return true
}

func validSHA256(value string) bool {
	if !strings.HasPrefix(value, "sha256:") || len(value) != len("sha256:")+64 {
		return false
	}
	for _, r := range strings.TrimPrefix(value, "sha256:") {
		if (r >= '0' && r <= '9') || (r >= 'a' && r <= 'f') {
			continue
		}
		return false
	}
	return true
}

func pathIncludes(parent, child string) bool {
	return parent == child || strings.HasPrefix(child, parent+"/")
}

func validateSyncPolicy(policy SyncPolicy, result *ValidationResult) {
	if policy.PublishPolicy != "" && !validPublishPolicy(policy.PublishPolicy) {
		result.Errors = append(result.Errors, fmt.Sprintf("sync.publish_policy %q is unsupported", policy.PublishPolicy))
	}
	if policy.WorkspaceCheckInterval != "" {
		if _, ok := ParseWorkspaceCheckInterval(policy.WorkspaceCheckInterval); !ok {
			result.Errors = append(result.Errors, fmt.Sprintf("sync.workspace_check_interval %q must be a non-negative Go duration, 0, or off", policy.WorkspaceCheckInterval))
		}
	}
}

// ParseWorkspaceCheckInterval parses a configured fetch interval. Zero disables the check.
func ParseWorkspaceCheckInterval(value string) (time.Duration, bool) {
	value = strings.TrimSpace(value)
	if value == "off" || value == "0" {
		return 0, true
	}
	interval, err := time.ParseDuration(value)
	return interval, err == nil && interval >= 0
}

func validPublishPolicy(value string) bool {
	switch value {
	case "auto", "never", "pr":
		return true
	default:
		return false
	}
}

func validateProductCatalog(root string, doc Document, result *ValidationResult) {
	path := filepath.Join(root, "catalog", "products.json")
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return
	}
	if err != nil {
		result.Errors = append(result.Errors, err.Error())
		return
	}
	var products []Product
	if err := json.Unmarshal(data, &products); err != nil {
		result.Errors = append(result.Errors, fmt.Sprintf("read product catalog %s: invalid JSON%s: %v", path, jsonErrorOffset(err), err))
		return
	}
	if err := detectLegacyProductGitURL(path, data); err != nil {
		result.Errors = append(result.Errors, err.Error())
		return
	}
	// Repo-catalog errors are reported once by validateRepoCatalog; here a
	// broken repo catalog only suppresses repo-link validation.
	repos, err := readRepoCatalog(filepath.Join(root, "catalog", "repos.json"))
	if err != nil {
		return
	}
	if err := validateProducts(path, products, manifestSkillIDs(doc), repoIDSet(repos)); err != nil {
		result.Errors = append(result.Errors, err.Error())
	}
}

func validateRepoCatalog(root string, result *ValidationResult) {
	if _, err := readRepoCatalog(filepath.Join(root, "catalog", "repos.json")); err != nil {
		result.Errors = append(result.Errors, err.Error())
	}
}

func manifestSkillIDs(doc Document) map[string]bool {
	out := make(map[string]bool, len(doc.Skills))
	for _, skill := range doc.Skills {
		out[skill.ID] = true
	}
	return out
}

func validateUmbrella(u Umbrella, result *ValidationResult) {
	if u.RecommendedPath == "" {
		return
	}
	if strings.TrimSpace(u.RecommendedPath) == "" {
		result.Errors = append(result.Errors, "umbrella.recommended_path must not be blank")
	}
}

func validateAgentGuidance(g AgentGuidance, result *ValidationResult) {
	for _, path := range g.Paths {
		if !portableIncludePath(path) {
			result.Errors = append(result.Errors, fmt.Sprintf("agent_guidance paths entry %q must be a relative path that stays inside the manifest repo", path))
		}
	}
}

func validateMount(m Mount, result *ValidationResult) {
	if !portableID(m.ID) {
		result.Errors = append(result.Errors, fmt.Sprintf("mount id %q must be lowercase kebab-case", m.ID))
	}
	if !validMountKind(m.Kind) {
		result.Errors = append(result.Errors, fmt.Sprintf("mount %q kind %q is unsupported", m.ID, m.Kind))
	}
	if !validMountMode(m.Mode) {
		result.Errors = append(result.Errors, fmt.Sprintf("mount %q mode %q is unsupported", m.ID, m.Mode))
	}
	gitURL := strings.TrimSpace(m.GitURL)
	if gitURL == "" {
		result.Errors = append(result.Errors, fmt.Sprintf("mount %q git_url is required", m.ID))
	} else if gitURL == "." {
		result.Errors = append(result.Errors, fmt.Sprintf("mount %q git_url must point at a separate content repository; \".\" self-mounts are no longer supported", m.ID))
	} else if strings.HasPrefix(gitURL, "git@") {
		result.Warnings = append(result.Warnings, fmt.Sprintf("mount %q uses SSH URL; gh auth login does not configure SSH keys", m.ID))
	}
	for _, includePath := range m.IncludePaths {
		if !portableIncludePath(includePath) {
			result.Errors = append(result.Errors, fmt.Sprintf("mount %q include_paths entry %q must be a relative path that stays inside the repo", m.ID, includePath))
		}
	}
}

func validateServices(services []Service, result *ValidationResult) map[string]bool {
	seen := map[string]bool{}
	for _, service := range services {
		validID := portableID(service.ID)
		if !validID {
			result.Errors = append(result.Errors, fmt.Sprintf("service id %q must be lowercase kebab-case", service.ID))
		} else if seen[service.ID] {
			result.Errors = append(result.Errors, fmt.Sprintf("duplicate service id %q", service.ID))
		} else {
			seen[service.ID] = true
		}
		validateService(service, result)
	}
	return seen
}

func validateService(service Service, result *ValidationResult) {
	if strings.TrimSpace(service.Purpose) == "" {
		result.Errors = append(result.Errors, fmt.Sprintf("service %q purpose is required", service.ID))
	}
	if !validServiceKind(service.Kind) {
		result.Errors = append(result.Errors, fmt.Sprintf("service %q kind %q is unsupported", service.ID, service.Kind))
	}
	if strings.TrimSpace(service.AuthRef) == "" {
		result.Errors = append(result.Errors, fmt.Sprintf("service %q auth_ref is required; use %q for public services", service.ID, "none"))
	} else if !validAuthRef(service.AuthRef) {
		result.Errors = append(result.Errors, fmt.Sprintf("service %q auth_ref %q must use op://, env://, broker://, or none", service.ID, service.AuthRef))
	}
	if service.AuthSetupURL != "" {
		setupURL, parseErr := url.Parse(service.AuthSetupURL)
		if parseErr == nil {
			setupURL.Fragment = ""
			setupURL.RawFragment = ""
		}
		var setupErr error
		if parseErr != nil {
			setupErr = parseErr
		} else {
			setupErr = ValidateAPIBaseURL(setupURL.String())
		}
		if err := setupErr; err != nil {
			result.Errors = append(result.Errors, fmt.Sprintf("service %q auth_setup_url: %v", service.ID, err))
		}
	}
	if service.DescribeRef == "" && service.Connection.IsZero() {
		result.Errors = append(result.Errors, fmt.Sprintf("service %q describe_ref or connection is required", service.ID))
	}
	if service.DescribeRef != "" && !validDescribeRef(service.DescribeRef) {
		result.Errors = append(result.Errors, fmt.Sprintf("service %q describe_ref %q must be an http(s) URL or a relative path inside the manifest repo", service.ID, service.DescribeRef))
	}
	if !service.Connection.IsZero() {
		switch service.Kind {
		case "mcp":
			validateServiceConnection(service.ID, service.Connection, result)
		case "http":
			validateHTTPServiceConnection(service.ID, service.Connection, result)
		}
	}
}

func validServiceKind(kind string) bool {
	switch kind {
	case "http", "mcp":
		return true
	default:
		return false
	}
}

func validAuthRef(value string) bool {
	if strings.TrimSpace(value) != value {
		return false
	}
	if value == "none" {
		return true
	}
	switch {
	case strings.HasPrefix(value, "env://"):
		return envVarName(strings.TrimPrefix(value, "env://"))
	case strings.HasPrefix(value, "op://"):
		return nonBlankURIRef(strings.TrimPrefix(value, "op://"))
	case strings.HasPrefix(value, "broker://"):
		return nonBlankURIRef(strings.TrimPrefix(value, "broker://"))
	default:
		return false
	}
}

func nonBlankURIRef(value string) bool {
	return value != "" && !strings.ContainsAny(value, " \t\r\n")
}

func envVarName(value string) bool {
	if value == "" {
		return false
	}
	for i, r := range value {
		if (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') || r == '_' {
			continue
		}
		if i > 0 && r >= '0' && r <= '9' {
			continue
		}
		return false
	}
	return true
}

func validDescribeRef(value string) bool {
	if strings.TrimSpace(value) != value || value == "" {
		return false
	}
	if validHTTPURL(value) {
		return true
	}
	return portableIncludePath(value)
}

func validHTTPURL(value string) bool {
	u, err := url.Parse(value)
	if err != nil {
		return false
	}
	return (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

// IsZero lets encoding/json's omitzero tag omit empty inline connections.
func (c ServiceConnection) IsZero() bool {
	return c.Type == "" &&
		c.Command == "" &&
		len(c.Args) == 0 &&
		len(c.Env) == 0 &&
		c.URL == "" &&
		len(c.Headers) == 0
}

// An http service's connection is only its API base URL. Credentials come
// from auth_ref at invocation, so the URL may not carry any: no userinfo, no
// query. Plain http is allowed only for loopback (local tests).
func validateHTTPServiceConnection(serviceID string, connection ServiceConnection, result *ValidationResult) {
	if connection.Command != "" || len(connection.Args) != 0 || len(connection.Env) != 0 || len(connection.Headers) != 0 {
		result.Errors = append(result.Errors, fmt.Sprintf("service %q is http; its connection takes only type and url", serviceID))
	}
	if connection.Type != "" && connection.Type != "http" {
		result.Errors = append(result.Errors, fmt.Sprintf("service %q connection.type %q must be http for an http service", serviceID, connection.Type))
	}
	if err := ValidateAPIBaseURL(connection.URL); err != nil {
		result.Errors = append(result.Errors, fmt.Sprintf("service %q connection.url: %v", serviceID, err))
	}
}

// ValidateAPIBaseURL checks an http service's API base URL.
func ValidateAPIBaseURL(value string) error {
	u, err := url.Parse(value)
	if err != nil || u.Host == "" {
		return fmt.Errorf("%q must be an absolute https URL", value)
	}
	if u.User != nil {
		return fmt.Errorf("must not contain credentials")
	}
	if u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return fmt.Errorf("must not contain a query or fragment")
	}
	switch u.Scheme {
	case "https":
		return nil
	case "http":
		if host := u.Hostname(); host == "localhost" || host == "127.0.0.1" || host == "::1" {
			return nil
		}
		return fmt.Errorf("%q must use https (http is allowed only for loopback)", value)
	default:
		return fmt.Errorf("%q must be an absolute https URL", value)
	}
}

func validateServiceConnection(serviceID string, connection ServiceConnection, result *ValidationResult) {
	if strings.TrimSpace(connection.Type) != connection.Type {
		result.Errors = append(result.Errors, fmt.Sprintf("service %q connection.type must not have surrounding whitespace", serviceID))
	}
	if strings.TrimSpace(connection.Command) != connection.Command {
		result.Errors = append(result.Errors, fmt.Sprintf("service %q connection.command must not have surrounding whitespace", serviceID))
	}
	if strings.TrimSpace(connection.URL) != connection.URL {
		result.Errors = append(result.Errors, fmt.Sprintf("service %q connection.url must not have surrounding whitespace", serviceID))
	}
	if connection.Command == "" && connection.URL == "" {
		result.Errors = append(result.Errors, fmt.Sprintf("service %q connection must include command or url", serviceID))
	}
	if connection.URL != "" && !validHTTPURL(connection.URL) {
		result.Errors = append(result.Errors, fmt.Sprintf("service %q connection.url %q must be an http(s) URL", serviceID, connection.URL))
	}
}

func validateRoles(roles []Role, mountIDs, skillIDs map[string]bool, tools map[string]Tool, serviceIDs map[string]bool, result *ValidationResult) {
	seen := map[string]bool{}
	for _, role := range roles {
		validID := portableID(role.ID)
		if !validID {
			result.Errors = append(result.Errors, fmt.Sprintf("role id %q must be lowercase kebab-case", role.ID))
		} else if seen[role.ID] {
			result.Errors = append(result.Errors, fmt.Sprintf("duplicate role id %q", role.ID))
		} else {
			seen[role.ID] = true
		}
		if strings.TrimSpace(role.Purpose) == "" {
			result.Errors = append(result.Errors, fmt.Sprintf("role %q purpose is required", role.ID))
		}
		for _, path := range role.GuidancePaths {
			if !portableIncludePath(path) {
				result.Errors = append(result.Errors, fmt.Sprintf("role %q guidance_paths entry %q must be a relative path that stays inside the manifest repo", role.ID, path))
			}
		}
		for _, id := range role.Mounts {
			if !portableID(id) {
				result.Errors = append(result.Errors, fmt.Sprintf("role %q mount selection %q must be lowercase kebab-case", role.ID, id))
			} else if !mountIDs[id] {
				result.Errors = append(result.Errors, fmt.Sprintf("role %q selects unknown mount %q", role.ID, id))
			}
		}
		for _, id := range role.Skills {
			if !portableNamespacedID(id) {
				result.Errors = append(result.Errors, fmt.Sprintf("role %q skill selection %q must be namespace:name with lowercase kebab-case parts", role.ID, id))
			} else if !skillIDs[id] {
				result.Errors = append(result.Errors, fmt.Sprintf("role %q selects unknown skill %q", role.ID, id))
			}
		}
		for _, id := range role.Tools {
			if !portableID(id) {
				result.Errors = append(result.Errors, fmt.Sprintf("role %q tool selection %q must be lowercase kebab-case", role.ID, id))
			} else if _, ok := tools[id]; !ok {
				result.Errors = append(result.Errors, fmt.Sprintf("role %q selects unknown tool %q", role.ID, id))
			}
		}
		for _, id := range role.Services {
			if !portableID(id) {
				result.Errors = append(result.Errors, fmt.Sprintf("role %q service selection %q must be lowercase kebab-case", role.ID, id))
			} else if !serviceIDs[id] {
				result.Errors = append(result.Errors, fmt.Sprintf("role %q selects unknown service %q", role.ID, id))
			}
		}
	}
}

// validateRoleOnlyMounts rejects role-only mounts that no role selects; such a
// mount could never be materialized.
func validateRoleOnlyMounts(mounts []Mount, roles []Role, result *ValidationResult) {
	selected := map[string]bool{}
	for _, role := range roles {
		for _, id := range role.Mounts {
			selected[id] = true
		}
	}
	for _, mount := range mounts {
		if RoleOnlyMount(mount) && !selected[mount.ID] {
			result.Errors = append(result.Errors, fmt.Sprintf("mount %q mode %q is not selected by any role; add it to a role's mounts or use another mode", mount.ID, MountModeRole))
		}
	}
}

func validateProfiles(profiles []Profile, skillIDs map[string]bool, result *ValidationResult) {
	seen := map[string]bool{}
	for _, profile := range profiles {
		validID := portableID(profile.ID)
		if !validID {
			result.Errors = append(result.Errors, fmt.Sprintf("profile id %q must be lowercase kebab-case", profile.ID))
		} else if seen[profile.ID] {
			result.Errors = append(result.Errors, fmt.Sprintf("duplicate profile id %q", profile.ID))
		} else {
			seen[profile.ID] = true
		}
		for _, id := range profile.Skills {
			if !portableNamespacedID(id) {
				result.Errors = append(result.Errors, fmt.Sprintf("profile %q skill selection %q must be namespace:name with lowercase kebab-case parts", profile.ID, id))
			} else if !skillIDs[id] {
				result.Errors = append(result.Errors, fmt.Sprintf("profile %q selects unknown skill %q", profile.ID, id))
			}
		}
	}
}

func validateSkill(s Skill, allowed, mountIDs map[string]bool, tools map[string]Tool, serviceIDs map[string]bool, result *ValidationResult) {
	if s.ID == "" {
		result.Errors = append(result.Errors, "skill id is required")
	} else {
		parts := strings.SplitN(s.ID, ":", 2)
		if len(parts) != 2 || !portableID(parts[0]) || !portableID(parts[1]) {
			result.Errors = append(result.Errors, fmt.Sprintf("skill id %q must be namespace:name with lowercase kebab-case parts", s.ID))
		} else if !allowed[parts[0]] {
			result.Errors = append(result.Errors, fmt.Sprintf("skill id %q uses namespace %q not declared by organization.id or allowed_external_namespaces", s.ID, parts[0]))
		}
	}
	if !portableID(s.InstallSlug) {
		result.Errors = append(result.Errors, fmt.Sprintf("skill %q install_slug must be lowercase kebab-case", s.ID))
	}
	sourceType := s.Source.Type
	switch sourceType {
	case "", "static":
		if s.Source.Tool != "" {
			result.Errors = append(result.Errors, fmt.Sprintf("skill %q source.tool is only valid when source.type is %q", s.ID, "tool"))
		}
		if s.Path == "" {
			result.Errors = append(result.Errors, fmt.Sprintf("skill %q path is required", s.ID))
		} else if filepath.IsAbs(s.Path) || pathEscapes(s.Path) {
			result.Errors = append(result.Errors, fmt.Sprintf("skill %q path must be relative and stay inside the manifest repo", s.ID))
		}
	case "tool":
		if !portableID(s.Source.Tool) {
			result.Errors = append(result.Errors, fmt.Sprintf("skill %q source.tool must be a lowercase kebab-case tool id", s.ID))
		} else if tool, ok := tools[s.Source.Tool]; !ok {
			result.Errors = append(result.Errors, fmt.Sprintf("skill %q source.tool references unknown tool %q", s.ID, s.Source.Tool))
		} else if strings.TrimSpace(tool.SkillInstall.Command) == "" {
			result.Errors = append(result.Errors, fmt.Sprintf("skill %q source.tool %q does not declare skill_install.command", s.ID, s.Source.Tool))
		}
		if s.Path != "" && (filepath.IsAbs(s.Path) || pathEscapes(s.Path)) {
			result.Errors = append(result.Errors, fmt.Sprintf("skill %q path must be relative and stay inside the materialized skills root", s.ID))
		}
	default:
		result.Errors = append(result.Errors, fmt.Sprintf("skill %q source.type %q is unsupported", s.ID, sourceType))
	}
	for _, req := range s.Requires {
		validateSkillRequirement(s.ID, req, mountIDs, tools, serviceIDs, result)
	}
}

func validateSkillRequirement(skillID, req string, mountIDs map[string]bool, tools map[string]Tool, serviceIDs map[string]bool, result *ValidationResult) {
	parts := strings.SplitN(req, ":", 2)
	if len(parts) != 2 || !portableID(parts[0]) || !portableID(parts[1]) {
		result.Errors = append(result.Errors, fmt.Sprintf("skill %q requires entry %q must be type:id with lowercase kebab-case parts", skillID, req))
		return
	}
	switch parts[0] {
	case "workspace":
		if !mountIDs[parts[1]] {
			result.Errors = append(result.Errors, fmt.Sprintf("skill %q requires unknown workspace or mount %q", skillID, parts[1]))
		}
	case "tool":
		if _, ok := tools[parts[1]]; !ok {
			result.Errors = append(result.Errors, fmt.Sprintf("skill %q requires unknown tool %q", skillID, parts[1]))
		}
	case "service":
		if !serviceIDs[parts[1]] {
			result.Errors = append(result.Errors, fmt.Sprintf("skill %q requires unknown service %q", skillID, parts[1]))
		}
	default:
		result.Errors = append(result.Errors, fmt.Sprintf("skill %q requires unsupported dependency type %q", skillID, parts[0]))
	}
}

func validateTool(t Tool, result *ValidationResult) {
	if !portableID(t.ID) {
		result.Errors = append(result.Errors, fmt.Sprintf("tool id %q must be lowercase kebab-case", t.ID))
	}
	if t.Mode != "" && t.Mode != "required" && t.Mode != "optional" {
		result.Errors = append(result.Errors, fmt.Sprintf("tool %q mode must be required or optional", t.ID))
	}
	if len(t.SkillInstall.Args) != 0 && strings.TrimSpace(t.SkillInstall.Command) == "" {
		result.Errors = append(result.Errors, fmt.Sprintf("tool %q skill_install.command is required when skill_install.args are provided", t.ID))
	}
	if t.SkillInstall.Command != "" && strings.TrimSpace(t.SkillInstall.Command) == "" {
		result.Errors = append(result.Errors, fmt.Sprintf("tool %q skill_install.command must not be blank", t.ID))
	}
}

// validMountKind accepts content mount kinds only. Code repositories are not
// mounts: declare them in catalog/repos.json and clone with my repos add.
func validMountKind(kind string) bool {
	switch kind {
	case "handbook", "customers", "meetings", "support", "fleet", "policy", "docs":
		return true
	default:
		return false
	}
}

func validMountMode(mode string) bool {
	switch mode {
	case "required", "default", "optional", MountModeRole:
		return true
	default:
		return false
	}
}

func portableIncludePath(value string) bool {
	if strings.TrimSpace(value) == "" || strings.TrimSpace(value) != value {
		return false
	}
	if strings.Contains(value, "\\") || strings.HasPrefix(value, "/") {
		return false
	}
	clean := pathpkg.Clean(value)
	if clean != value || clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
		return false
	}
	return true
}

func validateWorkspace(w Workspace, result *ValidationResult) {
	if !portableID(w.ID) {
		result.Errors = append(result.Errors, fmt.Sprintf("workspace id %q must be lowercase kebab-case", w.ID))
	}
	if strings.TrimSpace(w.GitURL) == "" {
		result.Errors = append(result.Errors, fmt.Sprintf("workspace %q git_url is required", w.ID))
	} else if strings.HasPrefix(w.GitURL, "git@") {
		result.Warnings = append(result.Warnings, fmt.Sprintf("workspace %q uses SSH URL; gh auth login does not configure SSH keys", w.ID))
	}
	if strings.TrimSpace(w.LocalPath) == "" {
		result.Errors = append(result.Errors, fmt.Sprintf("workspace %q local_path is required", w.ID))
	}
}

func validateProducts(path string, products []Product, knownSkillIDs, knownRepoIDs map[string]bool) error {
	seen := map[string]bool{}
	for _, product := range products {
		if !portableID(product.ID) {
			return fmt.Errorf("product catalog %s: product id %q must be lowercase kebab-case", path, product.ID)
		}
		if seen[product.ID] {
			return fmt.Errorf("product catalog %s: duplicate product id %q", path, product.ID)
		}
		seen[product.ID] = true
		for _, repoID := range product.Repos {
			if knownRepoIDs == nil || !knownRepoIDs[repoID] {
				return fmt.Errorf("product catalog %s: product %q links repo %q that is not declared in catalog/repos.json", path, product.ID, repoID)
			}
		}
		for _, skillID := range product.RelatedSkills {
			if !portableNamespacedID(skillID) {
				return fmt.Errorf("product catalog %s: product %q related skill %q must be namespace:name with lowercase kebab-case parts", path, product.ID, skillID)
			}
			if knownSkillIDs != nil && !knownSkillIDs[skillID] {
				return fmt.Errorf("product catalog %s: product %q related skill %q is not declared by manifest", path, product.ID, skillID)
			}
		}
	}
	return nil
}

func validateRepos(path string, repos []Repo) error {
	seen := map[string]bool{}
	for _, repo := range repos {
		if !portableID(repo.ID) {
			return fmt.Errorf("repo catalog %s: repo id %q must be lowercase kebab-case", path, repo.ID)
		}
		if seen[repo.ID] {
			return fmt.Errorf("repo catalog %s: duplicate repo id %q", path, repo.ID)
		}
		seen[repo.ID] = true
		if strings.TrimSpace(repo.GitURL) == "" {
			return fmt.Errorf("repo catalog %s: repo %q git_url is required", path, repo.ID)
		}
	}
	return nil
}

// detectLegacyProductGitURL rejects product entries that still carry git_url,
// naming the repos.json migration: products are business entities, not
// checkouts.
func detectLegacyProductGitURL(path string, data []byte) error {
	var raw []map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil // shape errors are reported by the typed unmarshal
	}
	for _, entry := range raw {
		if _, ok := entry["git_url"]; ok {
			id := ""
			if rawID, idOK := entry["id"]; idOK {
				_ = json.Unmarshal(rawID, &id)
			}
			return fmt.Errorf("product catalog %s: product %q carries git_url; products are business entities — move the repository to catalog/repos.json and link it via repos: [\"<repo-id>\"]", path, id)
		}
	}
	return nil
}

func repoIDSet(repos []Repo) map[string]bool {
	ids := make(map[string]bool, len(repos))
	for _, repo := range repos {
		ids[repo.ID] = true
	}
	return ids
}

func portableNamespacedID(value string) bool {
	parts := strings.SplitN(value, ":", 2)
	return len(parts) == 2 && portableID(parts[0]) && portableID(parts[1])
}

func jsonErrorOffset(err error) string {
	var syntaxErr *json.SyntaxError
	if errors.As(err, &syntaxErr) {
		return fmt.Sprintf(" at offset %d", syntaxErr.Offset)
	}
	var typeErr *json.UnmarshalTypeError
	if errors.As(err, &typeErr) {
		return fmt.Sprintf(" at offset %d", typeErr.Offset)
	}
	return ""
}

func pathEscapes(path string) bool {
	clean := filepath.Clean(path)
	return clean == ".." || strings.HasPrefix(clean, ".."+string(os.PathSeparator))
}

func portableID(value string) bool {
	if value == "" {
		return false
	}
	if value[0] == '-' || value[len(value)-1] == '-' {
		return false
	}
	for _, r := range value {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' {
			continue
		}
		return false
	}
	return true
}

func execCommand(name string, args ...string) ([]byte, error) {
	cmd := exec.Command(name, args...)
	if name == "git" {
		// GitHub authorization is established through gh immediately before
		// manifest Git operations. Supply gh's credential helper to this child
		// process as well so an authenticated HTTPS clone does not fall through
		// to Git's obsolete username/password prompt. This is invocation-local:
		// it does not rewrite the operator's global Git configuration.
		cmd.Env = GitEnv(os.Environ())
	}
	return cmd.CombinedOutput()
}

// GitEnv returns the environment my gives every Git child process: gh's
// credential helper for github.com HTTPS (invocation-local, never written to
// the operator's Git config) and GIT_TERMINAL_PROMPT=0, because my is operated
// by agents and installers that a password prompt would hang. Failures are
// explained by CloneFailureHint instead.
func GitEnv(base []string) []string {
	return setEnvValue(gitHubCredentialEnv(base), "GIT_TERMINAL_PROMPT", "0")
}

// CloneFailureHint turns a raw Git authentication failure into remediation.
func CloneFailureHint(gitURL, output string) string {
	return cloneFailureHint(gitURL, output)
}

func cloneFailureHint(gitURL, output string) string {
	lower := strings.ToLower(output)
	authFailed := strings.Contains(lower, "could not read username") ||
		strings.Contains(lower, "authentication failed") ||
		strings.Contains(lower, "terminal prompts disabled") ||
		strings.Contains(lower, "permission denied (publickey)") ||
		strings.Contains(lower, "repository not found")
	if !authFailed {
		return ""
	}
	if strings.HasPrefix(gitURL, "https://github.com/") {
		hint := "this looks like a private GitHub repository; run `gh auth login` (any protocol) and retry"
		if name, ok := access.GitHubRepositoryName(gitURL); ok {
			hint += ", or register the SSH URL git@github.com:" + name + ".git"
		}
		return hint
	}
	if strings.HasPrefix(gitURL, "git@github.com:") || strings.HasPrefix(gitURL, "ssh://") {
		return "SSH authentication to the Git host failed; add your SSH key (for GitHub: `gh auth login` with SSH, or `gh ssh-key add`) and retry"
	}
	return "Git authentication failed; make sure your credentials for this host work (`git ls-remote " + gitURL + "`) and retry"
}

func gitHubCredentialEnv(base []string) []string {
	env := append([]string(nil), base...)
	count := 0
	if value, ok := envValue(env, "GIT_CONFIG_COUNT"); ok {
		if parsed, err := strconv.Atoi(value); err == nil && parsed >= 0 {
			count = parsed
		}
	}
	env = setEnvValue(env, fmt.Sprintf("GIT_CONFIG_KEY_%d", count), "credential.https://github.com.helper")
	env = setEnvValue(env, fmt.Sprintf("GIT_CONFIG_VALUE_%d", count), "")
	count++
	env = setEnvValue(env, fmt.Sprintf("GIT_CONFIG_KEY_%d", count), "credential.https://github.com.helper")
	env = setEnvValue(env, fmt.Sprintf("GIT_CONFIG_VALUE_%d", count), "!gh auth git-credential")
	count++
	return setEnvValue(env, "GIT_CONFIG_COUNT", strconv.Itoa(count))
}

func envValue(env []string, key string) (string, bool) {
	prefix := key + "="
	for i := len(env) - 1; i >= 0; i-- {
		if strings.HasPrefix(env[i], prefix) {
			return strings.TrimPrefix(env[i], prefix), true
		}
	}
	return "", false
}

func setEnvValue(env []string, key, value string) []string {
	prefix := key + "="
	filtered := env[:0]
	for _, item := range env {
		if !strings.HasPrefix(item, prefix) {
			filtered = append(filtered, item)
		}
	}
	return append(filtered, prefix+value)
}

func cacheRoot(home string) string {
	return filepath.Join(home, ".local", "share", appDir)
}

func resolveHome(override string) (string, error) {
	if override != "" {
		return filepath.Abs(override)
	}
	return os.UserHomeDir()
}
