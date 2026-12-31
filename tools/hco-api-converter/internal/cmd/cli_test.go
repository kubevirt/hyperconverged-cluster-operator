package cmd_test

import (
	"fmt"
	"os"
	"path"
	"slices"
	"strings"
	"testing"

	"github.com/rogpeppe/go-internal/testscript"

	"github.com/kubevirt/hyperconverged-cluster-operator/tools/hco-api-converter/internal/cmd"
)

func TestMain(m *testing.M) {
	testscript.Main(m, map[string]func(){
		"hco-api-converter": cmd.CLI,
		"ln": func() {
			// the ln command is not supported in testscripts files. This function implements it,
			// to allow testing of symlink issues.
			if len(os.Args) != 4 {
				os.Stderr.Write(fmt.Appendf(nil, "expected 4 arguments, got %d", len(os.Args)))
				os.Exit(1)
			}

			if err := os.Symlink(os.Args[2], os.Args[3]); err != nil {
				os.Stderr.Write(fmt.Appendf(nil, "failed to link %s\n", os.Args[1]))
				os.Exit(1)
			}
			os.Exit(0)
		},
	})

}

func TestConverterCLI(t *testing.T) {
	testdataDir, err := getTestDataDir()
	if err != nil {
		t.Fatalf("can't get the testdata directory; %v", err)
	}

	testscript.Run(t, testscript.Params{
		Dir: testdataDir,
	})
}

func getTestDataDir() (string, error) {
	pwd, err := os.Getwd()
	if err != nil {
		return "", err
	}

	dirPath := ""
	for dir := range slices.Values([]string{"cmd", "internal", "hco-api-converter", "tools"}) {
		if strings.HasSuffix(pwd, dir) {
			break
		}

		dirPath = path.Join(dir, dirPath)
	}

	return path.Join(pwd, dirPath, "testdata"), nil
}
