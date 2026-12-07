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
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"testing"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/kraftr-tech/fga-topology-operator/test/utils"
)

const (
	// operatorNamespace and operatorName match `task kind:deploy` (Helm
	// release fga-topology-operator).
	operatorNamespace = "fga-topology-operator-system"
	operatorName      = "fga-topology-operator-controller-manager"
	openfgaNamespace  = "openfga"
	// presharedKey is the key in test/e2e/testdata/openfga-values.yaml.
	presharedKey = "e2e-preshared-key"
	// localPort is where the OpenFGA HTTP API is port-forwarded.
	localPort = 18080
)

var (
	portForward *exec.Cmd
	openfgaURL  = fmt.Sprintf("http://127.0.0.1:%d", localPort)
)

// TestE2E runs the e2e suite against the kind cluster prepared by
// `task test-e2e` (or `task kind:create kind:openfga kind:deploy`): OpenFGA
// v1.10.0 with Postgres in namespace openfga, and the operator installed
// from dist/chart.
//
// kubectl kuberc is disabled unless KUBECTL_KUBERC=true, so that local
// kubectl settings do not change the results.
func TestE2E(t *testing.T) {
	RegisterFailHandler(Fail)
	_, _ = fmt.Fprintf(GinkgoWriter, "Starting fga-topology-operator e2e test suite\n")
	RunSpecs(t, "e2e suite")
}

var _ = BeforeSuite(func() {
	if os.Getenv("KUBECTL_KUBERC") != "true" {
		Expect(os.Setenv("KUBECTL_KUBERC", "false")).To(Succeed())
	}

	By("checking that the operator is running")
	_, err := kubectl("-n", operatorNamespace, "rollout", "status", "deployment/"+operatorName, "--timeout=2m")
	Expect(err).NotTo(HaveOccurred(), "the operator is not deployed; run `task kind:deploy`")

	By("checking that OpenFGA is running")
	_, err = kubectl("-n", openfgaNamespace, "rollout", "status", "deployment/openfga", "--timeout=5m")
	Expect(err).NotTo(HaveOccurred(), "OpenFGA is not deployed; run `task kind:openfga`")

	By("port-forwarding the OpenFGA HTTP API")
	portForward = exec.Command("kubectl", "-n", openfgaNamespace, "port-forward", "svc/openfga",
		fmt.Sprintf("%d:8080", localPort))
	portForward.Stdout, portForward.Stderr = GinkgoWriter, GinkgoWriter
	Expect(portForward.Start()).To(Succeed())
	Eventually(func() error {
		resp, err := http.Get(openfgaURL + "/healthz")
		if err != nil {
			return err
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return fmt.Errorf("healthz returned %d", resp.StatusCode)
		}
		return nil
	}, 30*time.Second, time.Second).Should(Succeed())
})

var _ = AfterSuite(func() {
	if portForward != nil && portForward.Process != nil {
		_ = portForward.Process.Kill()
		_ = portForward.Wait()
	}
})

// kubectl runs kubectl with args and returns its standard output.
func kubectl(args ...string) (string, error) {
	return utils.Run(exec.Command("kubectl", args...))
}
