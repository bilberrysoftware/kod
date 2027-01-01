/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package internal

import (
	"bytes"
	"fmt"
	"kod/types"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

func CreateSecretFromDockerJsonInHomeLocation(namespace string, secretName string) error {
	// TODO check if it already exists, and don't create it if so (just output an info note)

	// construct kubectl command
	homedir, err := os.UserHomeDir()
	if err != nil {
		fmt.Println("Error getting user's home directory")
		return err
	}
	dockerConfigPath := filepath.Join(homedir, ".docker", "config.json")
	if CIMode() {
		if info, statErr := os.Stat(dockerConfigPath); statErr != nil || !info.Mode().IsRegular() {
			return WrapCIError(fmt.Errorf("docker config file is missing or not readable: %s", dockerConfigPath), "provide the Docker config file used for registry credentials before running with --ci")
		}
	}
	kubectlExec := exec.Command("kubectl", "create", "secret", "docker-registry", secretName, "--from-file=.dockerconfigjson="+dockerConfigPath, "-n", namespace)
	fmt.Println("Executing", kubectlExec.String())
	var kubectlOutput SaveOutput
	kubectlOutput.NoEchoToStdOut = true
	kubectlExec.Stdin = os.Stdin
	kubectlExec.Stdout = &kubectlOutput
	kubectlExec.Stderr = os.Stderr
	ConfigureCommand(kubectlExec)
	// Execute
	err = kubectlExec.Run()
	// Report any errors
	if err != nil {
		fmt.Println("Error executing kubectl create secret. Details:", kubectlOutput.String())
		return err
	}

	return nil
}

// WaitForNamespaceToExist
/* Waits for a K8s namespace to exist.
 * If kubectl fails, returns an error.
 * Returns true if exists at or before timeout.
 * Returns false if it didn't exist by timeout
 */
func WaitForNamespaceToExist(namespace string, period int, maxAttempts int) (bool, error) {
	// do an initial wait
	time.Sleep(time.Duration(period) * time.Second)

	// now try-and-wait until timeout (effectively initial + timeout) is exceeded
	for i := 0; i < maxAttempts; i++ {
		exists, err := NamespaceExists(namespace)
		if err != nil {
			return false, err
		}
		if exists {
			return true, nil
		}
		time.Sleep(time.Duration(period) * time.Second)
	}

	return false, nil
}

func NamespaceExists(namespace string) (bool, error) {
	kubectlExec := exec.Command("kubectl", "get", "ns", "-oyaml", namespace)
	//fmt.Println("Executing", kubectlExec.String())
	var kubectlOutput SaveOutput
	kubectlOutput.NoEchoToStdOut = true
	var kubectlErr bytes.Buffer
	kubectlExec.Stdin = os.Stdin
	kubectlExec.Stdout = &kubectlOutput
	kubectlExec.Stderr = &kubectlErr
	ConfigureCommand(kubectlExec)
	// Execute
	err := kubectlExec.Run()
	// Report any errors
	if err != nil {
		detail := strings.TrimSpace(kubectlErr.String())
		if strings.Contains(detail, "NotFound") || strings.Contains(strings.ToLower(detail), "not found") {
			return false, nil
		}
		fmt.Println("Error executing kubectl get ns. Details:", kubectlOutput.String(), detail)
		return false, err
	}

	// attempt to parse result as YAML
	newNs := types.K8sNamespace{}
	err = yaml.Unmarshal(kubectlOutput.SavedOutput, &newNs)
	if err != nil {
		fmt.Println("Error unmarshalling kubectl get ns -oyaml output. Details:", kubectlOutput.SavedOutput)
		return false, err
	}

	if newNs.Metadata.CreationTimestamp != "" && newNs.Status.Phase == "Active" {
		return true, nil
	}

	return false, nil
}

// EnsureNamespaceExistsOrCreatable verifies that the target namespace exists,
// or that the current account has permission to create namespaces (so Helm's
// --create-namespace can proceed). It fails before any Helm install attempt with
// a clear error when the namespace is missing and cannot be created.
func EnsureNamespaceExistsOrCreatable(namespace string) error {
	if _, err := exec.LookPath("kubectl"); err != nil {
		return fmt.Errorf("kubectl is required to verify namespace %q exists before installing: %w", namespace, err)
	}
	getCmd := exec.Command("kubectl", "get", "namespace", namespace)
	var getOut, authOut SaveOutput
	getOut.NoEchoToStdOut = true
	authOut.NoEchoToStdOut = true
	var getErr, authErr bytes.Buffer
	getCmd.Stdout = &getOut
	getCmd.Stderr = &getErr
	ConfigureCommand(getCmd)
	if err := getCmd.Run(); err == nil {
		return nil
	} else {
		authCmd := exec.Command("kubectl", "auth", "can-i", "create", "namespaces")
		authCmd.Stdout = &authOut
		authCmd.Stderr = &authErr
		ConfigureCommand(authCmd)
		authRunErr := authCmd.Run()
		answer := strings.ToLower(strings.TrimSpace(authOut.String()))
		if authRunErr == nil && answer == "yes" {
			return nil
		}
		getDetail := strings.TrimSpace(strings.TrimSpace(getErr.String()) + " " + strings.TrimSpace(getOut.String()))
		authDetail := strings.TrimSpace(strings.TrimSpace(authOut.String()) + " " + strings.TrimSpace(authErr.String()))
		if authDetail == "" {
			authDetail = "no answer"
		}
		return WrapCIError(fmt.Errorf("namespace %q does not exist or is not accessible and the current account cannot create namespaces (kubectl get namespace: %v %s; kubectl auth can-i create namespaces: %v %s); create the namespace first or grant permission",
			namespace, err, getDetail, authRunErr, authDetail), "provide KUBECONFIG and non-interactive cluster credentials before running with --ci")
	}
}
