// Copyright The Prometheus Authors
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
// http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package config

import (
	"path/filepath"
	"testing"

	"github.com/prometheus/common/promslog"
	"github.com/stretchr/testify/require"

	"github.com/prometheus/prometheus/model/labels"
	"github.com/prometheus/prometheus/model/relabel"
)

// TestKubernetesExampleDropsTerminalPodTargets verifies that the shipped
// Kubernetes example config does not keep scraping pods in a terminal phase.
// Otherwise a retained Succeeded or Failed pod can still point at an IP that
// Kubernetes has reassigned to a new pod, mixing the two pods' labels.
func TestKubernetesExampleDropsTerminalPodTargets(t *testing.T) {
	cfg, err := LoadFile(filepath.Join("..", "documentation", "examples", "prometheus-kubernetes.yml"), false, promslog.NewNopLogger())
	require.NoError(t, err)

	var podJob *ScrapeConfig
	for _, sc := range cfg.ScrapeConfigs {
		if sc.JobName == "kubernetes-pods" {
			podJob = sc
			break
		}
	}
	require.NotNil(t, podJob, "example config is missing the kubernetes-pods scrape job")

	for _, tc := range []struct {
		phase    string
		expected bool
	}{
		{phase: "Pending", expected: true},
		{phase: "Running", expected: true},
		{phase: "Unknown", expected: true},
		{phase: "Succeeded", expected: false},
		{phase: "Failed", expected: false},
	} {
		t.Run(tc.phase, func(t *testing.T) {
			lb := labels.NewBuilder(labels.FromStrings(
				"__address__", "10.0.0.1:8080",
				"__meta_kubernetes_namespace", "default",
				"__meta_kubernetes_pod_ip", "10.0.0.1",
				"__meta_kubernetes_pod_name", "pod-a",
				"__meta_kubernetes_pod_phase", tc.phase,
			))
			keep := relabel.ProcessBuilder(lb, podJob.RelabelConfigs...)
			require.Equal(t, tc.expected, keep, "target with pod phase %q was kept=%t", tc.phase, keep)
		})
	}

	// A completed pod whose IP has been reused must not survive next to the new
	// running pod that now owns the address.
	recycled := []labels.Labels{
		labels.FromStrings(
			"__address__", "10.0.0.1:8080",
			"__meta_kubernetes_namespace", "default",
			"__meta_kubernetes_pod_ip", "10.0.0.1",
			"__meta_kubernetes_pod_name", "completed-pod",
			"__meta_kubernetes_pod_phase", "Succeeded",
		),
		labels.FromStrings(
			"__address__", "10.0.0.1:8080",
			"__meta_kubernetes_namespace", "default",
			"__meta_kubernetes_pod_ip", "10.0.0.1",
			"__meta_kubernetes_pod_name", "running-pod",
			"__meta_kubernetes_pod_phase", "Running",
		),
	}
	var kept []string
	for _, l := range recycled {
		lb := labels.NewBuilder(l)
		if relabel.ProcessBuilder(lb, podJob.RelabelConfigs...) {
			kept = append(kept, lb.Get("__meta_kubernetes_pod_name"))
		}
	}
	require.Equal(t, []string{"running-pod"}, kept)
}
