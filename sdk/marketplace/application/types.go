// Package application defines the alpha application format and its offline evaluator.
package application

const Version = "marketplace.clusterdesk.local/v1alpha1"

type Template struct {
	APIVersion string   `json:"apiVersion"`
	Kind       string   `json:"kind"`
	Metadata   Metadata `json:"metadata"`
	Spec       Spec     `json:"spec"`
}

type Metadata struct {
	ID            string   `json:"id"`
	Version       string   `json:"version"`
	Title         string   `json:"title"`
	Description   string   `json:"description"`
	Categories    []string `json:"categories"`
	Documentation string   `json:"documentation"`
	Website       string   `json:"website,omitempty"`
	Icon          string   `json:"icon,omitempty"`
}

type Spec struct {
	Distribution  Distribution  `json:"distribution"`
	Compatibility Compatibility `json:"compatibility"`
	Deployment    Deployment    `json:"deployment"`
}

type Distribution struct {
	Repository     string `json:"repository"`
	Name           string `json:"name"`
	Version        string `json:"version"`
	ArchiveDigest  string `json:"archiveDigest"`
	ManifestDigest string `json:"manifestDigest,omitempty"`
	UpstreamStable string `json:"upstreamStable,omitempty"`
}

type Compatibility struct {
	OS                string   `json:"os"`
	Architectures     []string `json:"architectures"`
	Reconcilers       []string `json:"reconcilers"`
	MinimumHost       string   `json:"minimumHost,omitempty"`
	MinimumKubernetes string   `json:"minimumKubernetes,omitempty"`
}

type Deployment struct {
	Namespace Namespace `json:"namespace"`
	Profiles  []Profile `json:"profiles"`
}

type Namespace struct {
	ChartDefault       string   `json:"chartDefault,omitempty"`
	SuggestedName      string   `json:"suggestedName"`
	PreferredIsolation string   `json:"preferredIsolation"`
	Choices            []string `json:"choices"`
}

type Profile struct {
	ID            string        `json:"id"`
	Resources     Resources     `json:"resources"`
	Storage       []Mount       `json:"storage"`
	Configuration Configuration `json:"configuration"`
	Credentials   []Credential  `json:"credentials"`
	Dependencies  []Dependency  `json:"dependencies"`
	Networking    Networking    `json:"networking"`
	TLS           []TLS         `json:"tls"`
	Permissions   Permissions   `json:"permissions"`
	Health        Health        `json:"health"`
	Lifecycle     Lifecycle     `json:"lifecycle"`
	Experience    Experience    `json:"experience"`
	Qualification Qualification `json:"qualification"`
}

type Resources struct {
	Workload    string `json:"workload"`
	Minimum     *Size  `json:"minimum"`
	Recommended *Size  `json:"recommended"`
	Evidence    string `json:"evidence,omitempty"`
}

type Size struct {
	Scope   string `json:"scope"`
	CPU     string `json:"cpu"`
	Memory  string `json:"memory"`
	Storage string `json:"storage"`
}

type Mount struct {
	ClaimTemplate   string `json:"claimTemplate,omitempty"`
	SubPath         string `json:"subPath,omitempty"`
	Input           string `json:"input"`
	Purpose         string `json:"purpose"`
	Mount           string `json:"mount"`
	ReadOnly        bool   `json:"readOnly"`
	AccessMode      string `json:"accessMode,omitempty"`
	MinimumCapacity string `json:"minimumCapacity,omitempty"`
}

type Configuration struct {
	Inputs         []Input        `json:"inputs"`
	DistinctInputs [][]string     `json:"distinctInputs"`
	FixedValues    map[string]any `json:"fixedValues"`
}

type Input struct {
	ID           string     `json:"id"`
	Label        string     `json:"label"`
	Help         string     `json:"help"`
	Type         string     `json:"type"`
	Required     bool       `json:"required"`
	ValuesPath   []string   `json:"valuesPath"`
	Choices      []string   `json:"choices,omitempty"`
	Minimum      *int       `json:"minimum,omitempty"`
	Maximum      *int       `json:"maximum,omitempty"`
	RequiredKeys []string   `json:"requiredKeys,omitempty"`
	Scope        string     `json:"scope,omitempty"`
	Reload       string     `json:"reload,omitempty"`
	When         *Condition `json:"when,omitempty"`
	Default      any        `json:"default,omitempty"`
}

type Condition struct {
	Field  string `json:"field"`
	Equals any    `json:"equals"`
}

type Credential struct {
	ID                string   `json:"id"`
	Purpose           string   `json:"purpose"`
	Sources           []string `json:"sources"`
	RequiredKeys      []string `json:"requiredKeys"`
	SecretNamePath    []string `json:"secretNamePath"`
	RetainOnUninstall bool     `json:"retainOnUninstall"`
	Rotation          string   `json:"rotation"`
	Recovery          string   `json:"recovery,omitempty"`
}

type Dependency struct {
	ID             string     `json:"id"`
	Kind           string     `json:"kind"`
	Capability     string     `json:"capability"`
	Class          string     `json:"class"`
	Providers      []string   `json:"providers"`
	When           *Condition `json:"when,omitempty"`
	MinimumVersion string     `json:"minimumVersion,omitempty"`
	Requires       []string   `json:"requires,omitempty"`
}

type Networking struct {
	Endpoints []Endpoint `json:"endpoints"`
}

type Endpoint struct {
	ID                  string            `json:"id"`
	ApplicationProtocol string            `json:"applicationProtocol"`
	Ports               []Port            `json:"ports"`
	DefaultAudience     string            `json:"defaultAudience,omitempty"`
	Options             []Option          `json:"options"`
	Preferred           map[string]string `json:"preferred"`
	StableAddress       bool              `json:"stableAddress,omitempty"`
	FixedClientPort     int               `json:"fixedClientPort,omitempty"`
	Service             string            `json:"service,omitempty"`
	ServiceTypePath     []string          `json:"serviceTypePath,omitempty"`
}

type Port struct {
	ServicePortName string `json:"servicePortName"`
	ServicePort     int    `json:"servicePort"`
	Transport       string `json:"transport"`
	TargetPort      int    `json:"targetPort,omitempty"`
}

type Option struct {
	ID           string   `json:"id"`
	Audience     string   `json:"audience"`
	ServiceType  string   `json:"serviceType"`
	Route        string   `json:"route"`
	TLS          string   `json:"tls"`
	Requirements []string `json:"requirements,omitempty"`
}

type TLS struct {
	ID                 string   `json:"id"`
	Termination        string   `json:"termination"`
	CertificateSources []string `json:"certificateSources,omitempty"`
	Renewal            string   `json:"renewal,omitempty"`
	SecretType         string   `json:"secretType,omitempty"`
	CertificateKey     string   `json:"certificateKey,omitempty"`
	PrivateKey         string   `json:"privateKey,omitempty"`
	Mounts             []string `json:"mounts,omitempty"`
}

type Permissions struct {
	ExistingServiceAccount string   `json:"existingServiceAccount,omitempty"`
	HostReads              []string `json:"hostReads"`
	InstallerResources     []string `json:"installerResources"`
	RuntimeAPIAccess       bool     `json:"runtimeApiAccess"`
	ElevatedAccess         []string `json:"elevatedAccess"`
}

type Health struct {
	Workloads []Workload `json:"workloads"`
	Checks    []Check    `json:"checks"`
}

type Workload struct {
	Kind     string `json:"kind"`
	Count    int    `json:"count"`
	Schedule string `json:"schedule,omitempty"`
}

type Check struct {
	RequireReadinessProbe bool   `json:"requireReadinessProbe,omitempty"`
	Endpoint              string `json:"endpoint,omitempty"`
	Type                  string `json:"type"`
	Path                  string `json:"path,omitempty"`
}

type Lifecycle struct {
	RetainExistingClaims []string `json:"retainExistingClaims"`
	BackupInputs         []string `json:"backupInputs"`
	Recovery             string   `json:"recovery,omitempty"`
	Migration            string   `json:"migration,omitempty"`
}

type Experience struct {
	Destinations    []Destination `json:"destinations"`
	Onboarding      []string      `json:"onboarding"`
	Troubleshooting string        `json:"troubleshooting,omitempty"`
}

type Destination struct {
	ID           string `json:"id"`
	Endpoint     string `json:"endpoint"`
	Path         string `json:"path"`
	AudienceRole string `json:"audienceRole"`
}

type Qualification struct {
	Scenarios  []string `json:"scenarios"`
	Exclusions []string `json:"exclusions"`
}

type Intent struct {
	Cluster   string            `json:"cluster"`
	Namespace string            `json:"namespace"`
	Release   string            `json:"release"`
	Profile   string            `json:"profile"`
	Audiences map[string]string `json:"audiences,omitempty"`
	Options   map[string]string `json:"options,omitempty"`
	Answers   map[string]any    `json:"answers,omitempty"`
	Features  map[string]bool   `json:"features,omitempty"`
}

type Exposure struct {
	Endpoint    string `json:"endpoint"`
	Transport   string `json:"transport"`
	Port        int    `json:"port"`
	Audience    string `json:"audience"`
	ServiceType string `json:"serviceType"`
	Route       string `json:"route"`
	TLS         string `json:"tls"`
}
type Execution struct {
	Observed string `json:"observed"`
	Outcome  string `json:"outcome"`
}
type Policy struct {
	RequiredImages []string `json:"requiredImages"`
	Revision       string   `json:"revision"`
	PackageDigest  string   `json:"packageDigest"`
	Namespace      string   `json:"namespace"`
	Allow          bool     `json:"allow"`
	Elevated       []string `json:"elevated,omitempty"`
	RuntimeAPI     bool     `json:"runtimeAPI,omitempty"`
}

type Evidence struct {
	State    State  `json:"state"`
	Identity string `json:"identity,omitempty"`
	Provider string `json:"provider,omitempty"`
	Version  string `json:"version,omitempty"`
	Stale    bool   `json:"stale,omitempty"`
}

type Snapshot struct {
	LastExecution *Execution          `json:"lastExecution,omitempty"`
	NamespaceUID  string              `json:"namespaceUID"`
	Reconciler    string              `json:"reconciler"`
	Facts         map[string]Evidence `json:"facts"`
	Rendered      Effects             `json:"rendered"`
}

type Effects struct {
	Ports      []Exposure `json:"ports"`
	Resources  []string   `json:"resources"`
	Elevated   []string   `json:"elevated"`
	RuntimeAPI bool       `json:"runtimeAPI"`
	Workloads  []Workload `json:"workloads"`
	Mounts     []Mount    `json:"mounts,omitempty"`
	Images     []string   `json:"images,omitempty"`
	Digest     string     `json:"digest,omitempty"`
}

type Scenario struct {
	Intent   Intent   `json:"intent"`
	Policy   Policy   `json:"policy"`
	Snapshot Snapshot `json:"snapshot"`
}

type Reason struct {
	Check  string `json:"check"`
	State  State  `json:"state"`
	Remedy string `json:"remedy"`
}

type Alternative struct {
	Endpoint string   `json:"endpoint"`
	Option   string   `json:"option"`
	Status   Status   `json:"status"`
	Reasons  []Reason `json:"reasons"`
}

type Plan struct {
	LastExecution *Execution        `json:"lastExecution,omitempty"`
	Elevated      []string          `json:"elevated,omitempty"`
	Simulation    bool              `json:"simulation"`
	Status        Status            `json:"status"`
	Digest        string            `json:"digest,omitempty"`
	Selected      map[string]string `json:"selected"`
	Reasons       []Reason          `json:"reasons"`
	Warnings      []Reason          `json:"warnings"`
	Alternatives  []Alternative     `json:"alternatives"`
	Pending       []string          `json:"pending"`
}
