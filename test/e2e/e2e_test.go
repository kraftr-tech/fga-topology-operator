//go:build e2e

/*
Copyright 2026 The FGA Topology Operator Authors.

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

package e2e

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/kraftr-tech/fga-topology-operator/test/utils"
)

const (
	shopNS    = "shop"
	waitShort = 3 * time.Minute
	poll      = 2 * time.Second
)

var _ = Describe("FGA Topology Operator", Ordered, func() {
	// IDs captured along the journeys.
	var storeID, modelV1, modelV2 string

	AfterAll(func() {
		if CurrentSpecReport().Failed() {
			out, _ := kubectl("-n", operatorNamespace, "logs", "deployment/"+operatorName, "--tail=200")
			_, _ = fmt.Fprintf(GinkgoWriter, "operator logs:\n%s\n", out)
			out, _ = kubectl("get", "fgaservers,fgastores,fgamodels,fgatuplesets", "-A", "-o", "yaml")
			_, _ = fmt.Fprintf(GinkgoWriter, "custom resources:\n%s\n", out)
		}
	})

	BeforeAll(func() {
		By("removing what an earlier run left on the server and in the cluster")
		_, _ = kubectl("delete", "namespace", shopNS, "preview-42", "--ignore-not-found", "--wait", "--timeout=3m")
		for id, name := range listStoreNames() {
			if name == "shop" || name == "preview-42" {
				status, body := call(http.MethodDelete, "/stores/"+id, nil)
				Expect(status).To(Equal(http.StatusNoContent), body)
			}
		}
	})

	Context("operator RBAC", func() {
		sa := fmt.Sprintf("system:serviceaccount:%s:%s", operatorNamespace, operatorName)
		// One case per row of the "Operator RBAC" table of the design, and
		// the Secret verbs the operator must not have.
		DescribeTable("kubectl auth can-i",
			func(verb, resource, want string) {
				args := []string{"auth", "can-i", verb, resource, "--as", sa, "-A"}
				if res, sub, ok := strings.Cut(resource, "/"); ok {
					args[3] = res
					args = append(args, "--subresource="+sub)
				}
				out, _ := query(args...)
				Expect(strings.TrimSpace(out)).To(Equal(want))
			},
			Entry(nil, "get", "fgaservers.openfga.kraftr.io", "yes"),
			Entry(nil, "list", "fgastores.openfga.kraftr.io", "yes"),
			Entry(nil, "watch", "fgamodels.openfga.kraftr.io", "yes"),
			Entry(nil, "watch", "fgatuplesets.openfga.kraftr.io", "yes"),
			Entry(nil, "update", "fgaservers.openfga.kraftr.io", "no"),
			Entry(nil, "patch", "fgatuplesets.openfga.kraftr.io/status", "yes"),
			Entry(nil, "update", "fgastores.openfga.kraftr.io/status", "yes"),
			Entry(nil, "update", "fgamodels.openfga.kraftr.io/finalizers", "yes"),
			Entry(nil, "create", "configmaps", "yes"),
			Entry(nil, "patch", "configmaps", "yes"),
			Entry(nil, "delete", "configmaps", "yes"),
			Entry(nil, "get", "secrets", "yes"),
			Entry(nil, "list", "secrets", "no"),
			Entry(nil, "watch", "secrets", "no"),
			Entry(nil, "patch", "secrets", "no"),
			Entry(nil, "create", "events", "yes"),
			Entry(nil, "patch", "events.events.k8s.io", "yes"),
			Entry(nil, "get", "pods", "no"),
		)
	})

	Context("CUJ 1: first install of a backend", func() {
		It("creates the store, publishes the model and writes the tuples", func() {
			_, _ = kubectl("create", "namespace", shopNS)
			apply("test/e2e/testdata/cuj1-authz.yaml")
			waitReady(shopNS, "fgaserver/openfga", "fgastore/shop", "fgamodel/shop-v1", "fgatupleset/shop-admins")

			storeID = jsonpath(shopNS, "fgastore/shop", "{.status.storeId}")
			modelV1 = jsonpath(shopNS, "fgamodel/shop-v1", "{.status.modelId}")
			Expect(storeID).NotTo(BeEmpty())
			Expect(modelV1).NotTo(BeEmpty())

			By("publishing the ConfigMaps")
			Expect(jsonpath(shopNS, "configmap/shop-fga", "{.data.FGA_STORE_ID}")).To(Equal(storeID))
			Expect(jsonpath(shopNS, "configmap/shop-fga-v1", "{.data.FGA_MODEL_ID}")).To(Equal(modelV1))
			Expect(jsonpath(shopNS, "configmap/shop-fga-v1", "{.data.FGA_API_URL}")).
				To(Equal("http://openfga.openfga.svc.cluster.local:8080"))

			By("reporting the unpinned store ID")
			Expect(jsonpath(shopNS, "fgastore/shop",
				`{.status.conditions[?(@.type=="StoreIdNotPinned")].message}`)).To(ContainSubstring(storeID))

			By("writing the tuples on the server")
			Expect(readTuples(storeID)).To(ConsistOf(
				"user:alice@example.com admin api:shop", "user:bob@example.com admin api:shop"))
		})

		It("starts the backend with the published IDs", func() {
			apply("test/e2e/testdata/cuj1-app.yaml")
			_, err := kubectl("-n", shopNS, "rollout", "status", "deployment/shop-app", "--timeout=3m")
			Expect(err).NotTo(HaveOccurred())
			Eventually(func(g Gomega) {
				out, err := query("-n", shopNS, "logs", "deployment/shop-app")
				g.Expect(err).NotTo(HaveOccurred())
				g.Expect(out).To(ContainSubstring("FGA_STORE_ID=" + storeID))
				g.Expect(out).To(ContainSubstring("FGA_MODEL_ID=" + modelV1))
			}, waitShort, poll).Should(Succeed())
		})

		It("clears StoreIdNotPinned once the ID is pinned", func() {
			_, err := kubectl("-n", shopNS, "patch", "fgastore/shop", "--type=merge",
				"-p", fmt.Sprintf(`{"spec":{"storeId":%q}}`, storeID))
			Expect(err).NotTo(HaveOccurred())
			Eventually(func() string {
				return jsonpath(shopNS, "fgastore/shop", `{.status.conditions[?(@.type=="StoreIdNotPinned")].status}`)
			}, waitShort, poll).Should(BeEmpty())
			waitReady(shopNS, "fgastore/shop")
		})
	})

	Context("V4: write limit of the server", func() {
		It("refuses a Write of 101 tuple keys", func() {
			keys := make([]map[string]string, 0, 101)
			for i := range 101 {
				keys = append(keys, map[string]string{
					"user": fmt.Sprintf("user:u%d@example.com", i), "relation": "viewer", "object": "api:shop",
				})
			}
			status, body := call(http.MethodPost, "/stores/"+storeID+"/write",
				map[string]any{"writes": map[string]any{"tuple_keys": keys}})
			Expect(status).To(Equal(http.StatusBadRequest), body)
			Expect(body).To(ContainSubstring("exceeds"))
		})
	})

	Context("CUJ 2: model upgrade with a rolling update", func() {
		It("publishes v2 and moves the tuples and the backend to it", func() {
			apply("test/e2e/testdata/cuj2-upgrade.yaml")
			waitReady(shopNS, "fgamodel/shop-v2")
			modelV2 = jsonpath(shopNS, "fgamodel/shop-v2", "{.status.modelId}")
			Expect(modelV2).NotTo(BeEmpty())
			Expect(modelV2).NotTo(Equal(modelV1))

			Eventually(func() string {
				return jsonpath(shopNS, "fgatupleset/shop-admins", "{.status.modelId}")
			}, waitShort, poll).Should(Equal(modelV2))
			waitReady(shopNS, "fgatupleset/shop-admins")

			By("keeping v1 published for pods still on it")
			Expect(jsonpath(shopNS, "configmap/shop-fga-v1", "{.data.FGA_MODEL_ID}")).To(Equal(modelV1))
			Expect(jsonpath(shopNS, "configmap/shop-fga-v2", "{.data.FGA_MODEL_ID}")).To(Equal(modelV2))

			_, err := kubectl("-n", shopNS, "rollout", "status", "deployment/shop-app", "--timeout=3m")
			Expect(err).NotTo(HaveOccurred())
			Eventually(func(g Gomega) {
				out, err := query("-n", shopNS, "logs", "deployment/shop-app")
				g.Expect(err).NotTo(HaveOccurred())
				g.Expect(out).To(ContainSubstring("FGA_MODEL_ID=" + modelV2))
			}, waitShort, poll).Should(Succeed())
		})
	})

	Context("CUJ 4: revoking a bootstrap administrator", func() {
		It("deletes the removed tuple and keeps the others", func() {
			apply("test/e2e/testdata/cuj4-revoke.yaml")
			Eventually(func() string {
				return jsonpath(shopNS, "fgatupleset/shop-admins", "{.status.appliedCount}")
			}, waitShort, poll).Should(Equal("1"))
			waitReady(shopNS, "fgatupleset/shop-admins")
			Expect(readTuples(storeID)).To(ConsistOf("user:bob@example.com admin api:shop"))

			out, err := query("-n", shopNS, "get", "events", "--field-selector", "reason=TuplesApplied",
				"-o", "jsonpath={.items[*].message}")
			Expect(err).NotTo(HaveOccurred())
			Expect(out).To(ContainSubstring("deleted 1"))
		})
	})

	Context("CUJ 3: cluster rebuilt from Git", func() {
		It("reuses the model after a loss of status (V5)", func() {
			_, err := kubectl("-n", shopNS, "patch", "fgamodel/shop-v2", "--subresource=status", "--type=merge",
				"-p", `{"status":null}`)
			Expect(err).NotTo(HaveOccurred())
			Eventually(func() string {
				return jsonpath(shopNS, "fgamodel/shop-v2", "{.status.modelId}")
			}, waitShort, poll).Should(Equal(modelV2))
			waitReady(shopNS, "fgamodel/shop-v2")
		})

		It("adopts the pinned store and creates nothing on the server", func() {
			storesBefore := listStores()

			By("deleting every custom resource")
			_, err := kubectl("-n", shopNS, "delete", "fgatuplesets,fgamodels,fgastores,fgaservers", "--all", "--wait")
			Expect(err).NotTo(HaveOccurred())

			By("re-applying them from Git, with the store ID pinned")
			authz, err := readFile("test/e2e/testdata/cuj1-authz.yaml")
			Expect(err).NotTo(HaveOccurred())
			pinned := strings.Replace(authz, "  name: shop\n  publishConnection:",
				fmt.Sprintf("  name: shop\n  storeId: %s\n  publishConnection:", storeID), 1)
			Expect(pinned).NotTo(Equal(authz))
			applyStdin(pinned)
			apply("test/e2e/testdata/cuj2-upgrade.yaml")
			apply("test/e2e/testdata/cuj4-revoke.yaml")
			waitReady(shopNS, "fgaserver/openfga", "fgastore/shop", "fgamodel/shop-v1", "fgamodel/shop-v2",
				"fgatupleset/shop-admins")

			Expect(jsonpath(shopNS, "fgastore/shop", "{.status.storeId}")).To(Equal(storeID))
			Expect(jsonpath(shopNS, "fgamodel/shop-v1", "{.status.modelId}")).To(Equal(modelV1))
			Expect(jsonpath(shopNS, "fgamodel/shop-v2", "{.status.modelId}")).To(Equal(modelV2))
			Expect(jsonpath(shopNS, "fgatupleset/shop-admins", "{.status.appliedCount}")).To(Equal("1"))
			Expect(listStores()).To(Equal(storesBefore))
			Expect(readTuples(storeID)).To(ConsistOf("user:bob@example.com admin api:shop"))
			Expect(listModels(storeID)).To(ConsistOf(modelV1, modelV2))
		})
	})

	Context("CUJ 5: application removed", func() {
		It("deletes the namespace at once and leaves the store on the server", func() {
			apply("test/e2e/testdata/cuj5-preview-42.yaml")
			waitReady("preview-42", "fgastore/preview", "fgamodel/preview-v1", "fgatupleset/preview-admins")
			id := jsonpath("preview-42", "fgastore/preview", "{.status.storeId}")
			Expect(id).NotTo(BeEmpty())

			_, err := kubectl("delete", "namespace", "preview-42", "--wait", "--timeout=2m")
			Expect(err).NotTo(HaveOccurred())

			status, body := call(http.MethodGet, "/stores/"+id, nil)
			Expect(status).To(Equal(http.StatusOK), body)
			Expect(readTuples(id)).To(ConsistOf("user:carol@example.com admin api:preview"))
		})
	})

	Context("operator logs", func() {
		It("contain no forbidden error", func() {
			out, err := query("-n", operatorNamespace, "logs", "deployment/"+operatorName)
			Expect(err).NotTo(HaveOccurred())
			Expect(strings.ToLower(out)).NotTo(ContainSubstring("forbidden"))
		})
	})
})

// apply runs kubectl apply on a file of the repository.
func apply(path string) {
	GinkgoHelper()
	_, err := kubectl("apply", "-f", path)
	Expect(err).NotTo(HaveOccurred())
}

// applyStdin runs kubectl apply on manifest.
func applyStdin(manifest string) {
	GinkgoHelper()
	cmd := exec.Command("kubectl", "apply", "-f", "-")
	cmd.Stdin = strings.NewReader(manifest)
	_, err := utils.Run(cmd)
	Expect(err).NotTo(HaveOccurred())
}

// waitReady waits until every object has condition Ready=True.
func waitReady(ns string, objects ...string) {
	GinkgoHelper()
	args := append([]string{"-n", ns, "wait", "--for=condition=Ready", "--timeout=" + waitShort.String()}, objects...)
	_, err := kubectl(args...)
	Expect(err).NotTo(HaveOccurred())
}

// query runs kubectl and returns its standard output only, so that
// warnings on standard error do not end up in the result.
func query(args ...string) (string, error) {
	cmd := exec.Command("kubectl", args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return string(out), fmt.Errorf("kubectl %s: %w: %s", strings.Join(args, " "), err, stderr.String())
	}
	return string(out), nil
}

// jsonpath returns a field of an object, or "" when it cannot be read.
func jsonpath(ns, object, path string) string {
	out, err := query("-n", ns, "get", object, "-o", "jsonpath="+path)
	if err != nil {
		_, _ = fmt.Fprintf(GinkgoWriter, "%v\n", err)
		return ""
	}
	return strings.TrimSpace(out)
}

func readFile(path string) (string, error) {
	dir, err := utils.GetProjectDir()
	if err != nil {
		return "", err
	}
	out, err := os.ReadFile(filepath.Join(dir, path))
	return string(out), err
}

// call sends a raw request to the OpenFGA HTTP API through the port-forward.
// It uses net/http, not go-sdk, so that the depguard rule holds.
func call(method, path string, body any) (int, string) {
	GinkgoHelper()
	var r io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		Expect(err).NotTo(HaveOccurred())
		r = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, openfgaURL+path, r)
	Expect(err).NotTo(HaveOccurred())
	req.Header.Set("Authorization", "Bearer "+presharedKey)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	Expect(err).NotTo(HaveOccurred())
	defer func() { _ = resp.Body.Close() }()
	out, err := io.ReadAll(resp.Body)
	Expect(err).NotTo(HaveOccurred())
	return resp.StatusCode, string(out)
}

// readTuples returns every tuple of the store as `user relation object`.
func readTuples(storeID string) []string {
	GinkgoHelper()
	var out []string
	token := ""
	for {
		req := map[string]any{"page_size": 100}
		if token != "" {
			req["continuation_token"] = token
		}
		status, body := call(http.MethodPost, "/stores/"+storeID+"/read", req)
		Expect(status).To(Equal(http.StatusOK), body)
		var resp struct {
			Tuples []struct {
				Key struct{ User, Relation, Object string } `json:"key"`
			} `json:"tuples"`
			ContinuationToken string `json:"continuation_token"`
		}
		Expect(json.Unmarshal([]byte(body), &resp)).To(Succeed())
		for _, t := range resp.Tuples {
			out = append(out, t.Key.User+" "+t.Key.Relation+" "+t.Key.Object)
		}
		if resp.ContinuationToken == "" {
			return out
		}
		token = resp.ContinuationToken
	}
}

// listStores returns the IDs of every store on the server.
func listStores() []string {
	GinkgoHelper()
	status, body := call(http.MethodGet, "/stores?page_size=100", nil)
	Expect(status).To(Equal(http.StatusOK), body)
	var resp struct {
		Stores []struct{ ID string } `json:"stores"`
	}
	Expect(json.Unmarshal([]byte(body), &resp)).To(Succeed())
	ids := make([]string, 0, len(resp.Stores))
	for _, s := range resp.Stores {
		ids = append(ids, s.ID)
	}
	return ids
}

// listStoreNames returns the name of every store on the server, by ID.
func listStoreNames() map[string]string {
	GinkgoHelper()
	status, body := call(http.MethodGet, "/stores?page_size=100", nil)
	Expect(status).To(Equal(http.StatusOK), body)
	var resp struct {
		Stores []struct{ ID, Name string } `json:"stores"`
	}
	Expect(json.Unmarshal([]byte(body), &resp)).To(Succeed())
	names := make(map[string]string, len(resp.Stores))
	for _, s := range resp.Stores {
		names[s.ID] = s.Name
	}
	return names
}

// listModels returns the IDs of every model of the store.
func listModels(storeID string) []string {
	GinkgoHelper()
	status, body := call(http.MethodGet, "/stores/"+storeID+"/authorization-models?page_size=100", nil)
	Expect(status).To(Equal(http.StatusOK), body)
	var resp struct {
		Models []struct{ ID string } `json:"authorization_models"`
	}
	Expect(json.Unmarshal([]byte(body), &resp)).To(Succeed())
	ids := make([]string, 0, len(resp.Models))
	for _, m := range resp.Models {
		ids = append(ids, m.ID)
	}
	return ids
}
