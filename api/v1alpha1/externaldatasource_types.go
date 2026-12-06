/*
Copyright 2026 HITSZ Open Source Association

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package v1alpha1

import (
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
)

type AuthMethod string

const (
	AuthMethodBasic  AuthMethod = "basic"
	AuthMethodBearer AuthMethod = "bearer"
	AuthMethodQuery  AuthMethod = "query"
)

// ExternalDataSourceAuthBasic defines the basic authentication method for an external data source.
type ExternalDataSourceAuthBasic struct {
	// username is the username for basic authentication.
	// +kubebuilder:validation:Required
	Username string `json:"username"`

	// password is the password for basic authentication.
	// +kubebuilder:validation:Required
	PasswordSecretRef corev1.SecretKeySelector `json:"passwordSecretRef"`
}

// ExternalDataSourceAuthBearer defines the bearer token authentication method for an external data source.
type ExternalDataSourceAuthBearer struct {
	// token is the bearer token for authentication.
	// +kubebuilder:validation:Required
	TokenSecretRef corev1.SecretKeySelector `json:"tokenSecretRef"`
}

// ExternalDataSourceAuthQuery defines the query parameter authentication method for an external data source.
type ExternalDataSourceAuthQuery struct {
	// key is the key for the query parameter.
	// +kubebuilder:validation:Required
	Key string `json:"key"`

	// value is the value for the query parameter.
	// +kubebuilder:validation:Required
	ValueSecretRef corev1.SecretKeySelector `json:"valueSecretRef"`
}

// ExternalDataSourceAuthSpec defines authentication configuration.
// +kubebuilder:validation:XValidation:rule="(self.method == 'basic') == has(self.basic)",message="basic configuration must match authentication method"
// +kubebuilder:validation:XValidation:rule="(self.method == 'bearer') == has(self.bearer)",message="bearer configuration must match authentication method"
// +kubebuilder:validation:XValidation:rule="(self.method == 'query') == has(self.query)",message="query configuration must match authentication method"
type ExternalDataSourceAuthSpec struct {
	// +kubebuilder:validation:Required
	// +kubebuilder:validation:Enum=basic;bearer;query
	Method AuthMethod `json:"method"`

	// +optional
	Basic *ExternalDataSourceAuthBasic `json:"basic,omitempty"`

	// +optional
	Bearer *ExternalDataSourceAuthBearer `json:"bearer,omitempty"`

	// +optional
	Query *ExternalDataSourceAuthQuery `json:"query,omitempty"`
}

type ParseRule string

const (
	ParseRuleSingBox ParseRule = "sing-box"
)

// ExternalDataSourceSpec defines the desired state of ExternalDataSource.
type ExternalDataSourceSpec struct {
	// url is the URL of the external network endpoints.
	// +kubebuilder:validation:Required
	// +kubebuilder:validation:Pattern=`^(http|https)://[^\s/$.?#].[^\s]*$`
	Url string `json:"url"`

	// updateInterval is the interval at which the external data source should be updated.
	// +optional
	// +kubebuilder:default="6h"
	UpdateInterval string `json:"updateInterval,omitempty"`

	// parseRule is the rule used to parse the data from the external data source.
	// +optional
	// +kubebuilder:default="sing-box"
	// +kubebuilder:validation:Enum=sing-box
	ParseRule ParseRule `json:"parseRule,omitempty"`

	// auth defines the authentication configuration for accessing the external data source.
	// +optional
	Auth *ExternalDataSourceAuthSpec `json:"auth,omitempty"`
}

// ExternalDataSourceStatus defines the observed state of ExternalDataSource.
type ExternalDataSourceStatus struct {
	// ObservedGeneration is the last observed generation of the ExternalDataSource.
	// +optional
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`

	// SHA256 is the SHA256 hash of the last successful synchronization.
	// +optional
	SHA256 string `json:"sha256,omitempty"`

	// LastAttemptTime is the time of the last synchronization attempt.
	// +optional
	LastAttemptTime *metav1.Time `json:"lastAttemptTime,omitempty"`

	// LastSuccessfulSyncTime is the time of the last successful synchronization.
	// +optional
	LastSuccessfulSyncTime *metav1.Time `json:"lastSuccessfulSyncTime,omitempty"`

	// NextSyncTime is the expected time of the next synchronization.
	// +optional
	NextSyncTime *metav1.Time `json:"nextSyncTime,omitempty"`

	// EndpointCount is the number of endpoints from the last successful sync.
	// +kubebuilder:validation:Minimum=0
	EndpointCount int32 `json:"endpointCount"`

	// Conditions represent the current state of the external data source.
	// +optional
	// +listType=map
	// +listMapKey=type
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}

// ExternalDataSource is the Schema for the external data sources
// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:printcolumn:name="Ready",type=string,JSONPath=`.status.conditions[?(@.type=="Ready")].status`
// +kubebuilder:printcolumn:name="Endpoints",type=integer,JSONPath=`.status.endpointCount`
// +kubebuilder:printcolumn:name="Last Sync",type=date,JSONPath=`.status.lastSuccessfulSyncTime`
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=`.metadata.creationTimestamp`
type ExternalDataSource struct {
	metav1.TypeMeta `json:",inline"`

	// +optional
	metav1.ObjectMeta `json:"metadata,omitzero"`

	// +required
	Spec ExternalDataSourceSpec `json:"spec"`

	// +optional
	Status ExternalDataSourceStatus `json:"status,omitzero"`
}

// ExternalDataSourceList contains a list of ExternalDataSource
// +kubebuilder:object:root=true
type ExternalDataSourceList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitzero"`
	Items           []ExternalDataSource `json:"items"`
}

func init() {
	SchemeBuilder.Register(func(s *runtime.Scheme) error {
		s.AddKnownTypes(SchemeGroupVersion, &ExternalDataSource{}, &ExternalDataSourceList{})
		return nil
	})
}
