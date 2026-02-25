package e2e_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/k3s"
)

func TestCommentSystemE2E(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping e2e test in short mode")
	}

	ctx := context.Background()
	projectDir, err := os.Getwd()
	require.NoError(t, err)

	// Start k3s container
	t.Log("Starting k3s container...")
	k3sContainer, err := k3s.Run(ctx, "rancher/k3s:v1.31.2-k3s1",
		testcontainers.WithExposedPorts("30080/tcp"),
	)
	require.NoError(t, err)
	defer func() {
		require.NoError(t, k3sContainer.Terminate(ctx))
	}()

	// Build Docker images
	t.Log("Building backend Docker image...")
	buildImage(t, filepath.Join(projectDir, "backend"), "comment-backend:latest")

	t.Log("Building frontend Docker image...")
	buildImage(t, filepath.Join(projectDir, "frontend"), "comment-frontend:latest")

	// Save images as tarballs and import into k3s
	t.Log("Importing images into k3s...")
	for _, img := range []string{"comment-backend:latest", "comment-frontend:latest"} {
		importImageToK3s(t, ctx, k3sContainer, img)
	}

	// Apply k8s manifests in order
	t.Log("Applying Kubernetes manifests...")
	for _, manifest := range []string{"postgres.yaml", "backend.yaml", "frontend.yaml"} {
		applyManifest(t, ctx, k3sContainer, filepath.Join(projectDir, "k8s", manifest))
	}

	// Wait for all deployments to be ready
	t.Log("Waiting for deployments to be ready...")
	waitForDeployment(t, ctx, k3sContainer, "postgres", 120*time.Second)
	waitForDeployment(t, ctx, k3sContainer, "backend", 120*time.Second)
	waitForDeployment(t, ctx, k3sContainer, "frontend", 120*time.Second)

	// Get the frontend URL via the NodePort
	frontendURL := getFrontendURL(t, ctx, k3sContainer)
	t.Logf("Frontend URL: %s", frontendURL)

	// Wait for frontend to be reachable
	waitForHTTP(t, frontendURL+"/", 60*time.Second)

	// Test: POST a comment
	t.Log("Testing POST /api/comments...")
	commentPayload := map[string]string{
		"author": "e2e-tester",
		"body":   "Hello from the e2e test!",
	}
	payloadBytes, err := json.Marshal(commentPayload)
	require.NoError(t, err)

	resp, err := http.Post(frontendURL+"/api/comments", "application/json", bytes.NewReader(payloadBytes))
	require.NoError(t, err)
	defer resp.Body.Close()
	assert.Equal(t, http.StatusCreated, resp.StatusCode)

	var createdComment map[string]interface{}
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&createdComment))
	assert.Equal(t, "e2e-tester", createdComment["author"])
	assert.Equal(t, "Hello from the e2e test!", createdComment["body"])

	// Test: GET comments
	t.Log("Testing GET /api/comments...")
	resp2, err := http.Get(frontendURL + "/api/comments")
	require.NoError(t, err)
	defer resp2.Body.Close()
	assert.Equal(t, http.StatusOK, resp2.StatusCode)

	var comments []map[string]interface{}
	require.NoError(t, json.NewDecoder(resp2.Body).Decode(&comments))
	require.Len(t, comments, 1)
	assert.Equal(t, "e2e-tester", comments[0]["author"])
	assert.Equal(t, "Hello from the e2e test!", comments[0]["body"])

	// Test: GET / serves HTML
	t.Log("Testing GET / serves HTML...")
	resp3, err := http.Get(frontendURL + "/")
	require.NoError(t, err)
	defer resp3.Body.Close()
	assert.Equal(t, http.StatusOK, resp3.StatusCode)
	bodyBytes, err := io.ReadAll(resp3.Body)
	require.NoError(t, err)
	assert.Contains(t, string(bodyBytes), "<html")

	// Run Playwright browser tests
	t.Log("Running Playwright browser tests...")
	runPlaywrightTests(t, projectDir, frontendURL)

	t.Log("All e2e tests passed!")
}

func buildImage(t *testing.T, contextDir, tag string) {
	t.Helper()
	cmd := exec.Command("docker", "build", "-t", tag, contextDir)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	require.NoError(t, cmd.Run(), "failed to build image %s", tag)
}

func importImageToK3s(t *testing.T, ctx context.Context, c *k3s.K3sContainer, image string) {
	t.Helper()

	// Save image to a tarball
	tmpFile, err := os.CreateTemp("", "image-*.tar")
	require.NoError(t, err)
	defer os.Remove(tmpFile.Name())
	tmpFile.Close()

	cmd := exec.Command("docker", "save", "-o", tmpFile.Name(), image)
	require.NoError(t, cmd.Run(), "failed to save image %s", image)

	// Use docker cp to copy the file into the container
	containerID := c.GetContainerID()
	remotePath := fmt.Sprintf("/tmp/%s.tar", strings.ReplaceAll(image, "/", "_"))

	cpCmd := exec.Command("docker", "cp", tmpFile.Name(), fmt.Sprintf("%s:%s", containerID, remotePath))
	require.NoError(t, cpCmd.Run(), "failed to copy image tarball into k3s container")

	// Import the image using k3s ctr
	exitCode, output, err := c.Exec(ctx, []string{"ctr", "images", "import", remotePath})
	require.NoError(t, err)
	require.Equal(t, 0, exitCode, "failed to import image: %s", readOutput(output))
}

func applyManifest(t *testing.T, ctx context.Context, c *k3s.K3sContainer, manifestPath string) {
	t.Helper()

	containerID := c.GetContainerID()
	remotePath := fmt.Sprintf("/tmp/%s", filepath.Base(manifestPath))

	cpCmd := exec.Command("docker", "cp", manifestPath, fmt.Sprintf("%s:%s", containerID, remotePath))
	require.NoError(t, cpCmd.Run(), "failed to copy manifest into k3s container")

	exitCode, output, err := c.Exec(ctx, []string{"kubectl", "apply", "-f", remotePath})
	require.NoError(t, err)
	require.Equal(t, 0, exitCode, "failed to apply manifest %s: %s", manifestPath, readOutput(output))
}

func waitForDeployment(t *testing.T, ctx context.Context, c *k3s.K3sContainer, name string, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		exitCode, _, _ := c.Exec(ctx, []string{
			"kubectl", "rollout", "status",
			"deployment/" + name,
			"--timeout=5s",
		})
		if exitCode == 0 {
			return
		}
		time.Sleep(5 * time.Second)
	}
	// Print debug info on failure
	_, output, _ := c.Exec(ctx, []string{"kubectl", "get", "pods", "-o", "wide"})
	t.Fatalf("deployment %s not ready after %v. Pods:\n%s", name, timeout, readOutput(output))
}

func getFrontendURL(t *testing.T, ctx context.Context, c *k3s.K3sContainer) string {
	t.Helper()
	host, err := c.Host(ctx)
	require.NoError(t, err)
	mappedPort, err := c.MappedPort(ctx, "30080/tcp")
	require.NoError(t, err)
	return fmt.Sprintf("http://%s:%s", host, mappedPort.Port())
}

func waitForHTTP(t *testing.T, url string, timeout time.Duration) {
	t.Helper()
	client := &http.Client{Timeout: 5 * time.Second}
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		resp, err := client.Get(url)
		if err == nil {
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return
			}
		}
		time.Sleep(2 * time.Second)
	}
	t.Fatalf("URL %s not reachable after %v", url, timeout)
}

func runPlaywrightTests(t *testing.T, projectDir, frontendURL string) {
	t.Helper()
	testsDir := filepath.Join(projectDir, "tests")

	cmd := exec.Command("npx", "playwright", "test")
	cmd.Dir = testsDir
	cmd.Env = append(os.Environ(), "FRONTEND_URL="+frontendURL)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	require.NoError(t, cmd.Run(), "Playwright tests failed")
}

func readOutput(r io.Reader) string {
	if r == nil {
		return ""
	}
	b, _ := io.ReadAll(r)
	return string(b)
}
