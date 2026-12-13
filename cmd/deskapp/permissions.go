package main

import (
	"bytes"
	"errors"
	"os"

	"clusterdesk.local/clusterdesk/sdk/viewer"
	"go.yaml.in/yaml/v3"
)

func permissionReport(b []byte) ([]byte, error) {
	p, err := viewer.DescribePermissions(b)
	if err != nil {
		return nil, err
	}
	return yaml.Marshal(p)
}
func verifyReport(root *os.Root, b []byte) error {
	if _, err := root.Lstat("permissions.yaml"); os.IsNotExist(err) {
		return nil
	}
	actual, err := draftFile(root, "permissions.yaml", 64<<10)
	if err != nil {
		return err
	}
	expected, err := permissionReport(b)
	if err != nil {
		return err
	}
	if !bytes.Equal(actual, expected) {
		return errors.New("permissions.yaml is stale or edited. Regenerate it with deskapp permissions in the project directory")
	}
	return nil
}
func printPermissions(dir string) error {
	root, err := openProject(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	b, _, err := projectManifest(root)
	if err != nil {
		return err
	}
	report, err := permissionReport(b)
	if err != nil {
		return err
	}
	_, err = os.Stdout.Write(report)
	return err
}
