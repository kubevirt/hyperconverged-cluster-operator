package cmd

import (
	"bufio"
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path"
	"regexp"
	"slices"
	"strings"
	"syscall"

	y3 "gopkg.in/yaml.v3"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/yaml"

	hcov1 "github.com/kubevirt/hyperconverged-cluster-operator/api/v1"
	hcov1beta1 "github.com/kubevirt/hyperconverged-cluster-operator/api/v1beta1"
)

func CLI() {
	parseFlags()

	reader, err := getInput()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	outBuff := new(bytes.Buffer)

	docs, err := splitYAMLDocuments(reader)
	if err != nil {
		fmt.Fprintf(os.Stderr, "parsing failed: %v", err)
		os.Exit(1)
	}

	foundV1Beta1 := false
	for _, obj := range docs {
		found, err := handleOneObject(obj, outBuff)
		if err != nil {
			fmt.Fprintln(os.Stderr, err.Error())
			os.Exit(1)
		}

		if found {
			foundV1Beta1 = true
		}
	}

	if !foundV1Beta1 {
		fmt.Fprintf(os.Stderr, "No v1 v1beta1 objects found; nothing to do\n")
		if inplaceUpdate {
			return
		}
	}

	if err = writeToFile(outBuff); err != nil {
		fmt.Fprintln(os.Stderr, err.Error())
		os.Exit(1)
	}
}

func unmarshalYAML(data []byte, out any) error {
	var generic any
	if err := y3.Unmarshal(data, &generic); err != nil {
		return err
	}

	jsonBytes, err := json.Marshal(generic)
	if err != nil {
		return err
	}

	return json.Unmarshal(jsonBytes, out)
}

type doc []byte

func (o doc) getBytes() ([]byte, bool, error) {
	if len(o) == 0 {
		return nil, false, nil
	}

	typeMeta := new(metav1.TypeMeta)
	if err := unmarshalYAML(o, typeMeta); err != nil {
		return o, false, nil
	}

	if typeMeta.Kind != "HyperConverged" || typeMeta.APIVersion != hcov1beta1.APIVersion {
		return o, false, nil
	}

	return convertV1beta1ToV1(o)
}

func splitYAMLDocuments(data io.Reader) ([]doc, error) {
	var (
		docs    []doc
		current = new(bytes.Buffer)
	)

	if closable, ok := data.(io.Closer); ok {
		defer closable.Close()
	}

	reader := bufio.NewReaderSize(data, 64*1024)
	for {
		eof := false
		line, err := reader.ReadBytes('\n')
		if err != nil {
			if err != io.EOF {
				return nil, fmt.Errorf("failed to parse the input YAML stream; %w", err)
			}
			eof = true
		}

		if bytes.HasPrefix(line, []byte("---")) {
			if current.Len() > 0 {
				docs = append(docs, doc(slices.Clone(current.Bytes())))
			}
			current.Reset()

			docs = append(docs, doc(line))

			if eof {
				break
			}

			continue
		}

		current.Write(line)
		if eof {
			break
		}
	}

	if current.Len() > 0 {
		docs = append(docs, slices.Clone(current.Bytes()))
	}

	return docs, nil
}

func handleOneObject(obj doc, outBuff io.Writer) (bool, error) {
	objBytes, isv1beta1, err := obj.getBytes()
	if err != nil {
		return false, err
	}

	if len(objBytes) == 0 {
		return false, nil
	}

	return isv1beta1, writeObject(objBytes, outBuff)
}

var statusRe = regexp.MustCompile(`(?m)^status:[ \t]*(?:[ \t]+{.*})?(?:[ \t]*#.*)?$`)

func convertV1beta1ToV1(obj []byte) ([]byte, bool, error) {
	var generic map[string]any
	if err := y3.Unmarshal(obj, &generic); err != nil {
		return nil, false, err
	}
	_, hasStatus := generic["status"]

	jsonBytes, err := json.Marshal(generic)
	if err != nil {
		return nil, false, err
	}

	v1beta1HC := new(hcov1beta1.HyperConverged)
	if err := json.Unmarshal(jsonBytes, v1beta1HC); err != nil {
		return nil, false, err
	}

	if v1beta1HC.Kind != "HyperConverged" || v1beta1HC.APIVersion != hcov1beta1.APIVersion {
		return nil, false, fmt.Errorf("only v1beta1 HyperConverged objects are supported")
	}

	v1HC := new(hcov1.HyperConverged)
	err = v1beta1HC.ConvertTo(v1HC)
	if err != nil {
		return nil, false, err
	}

	v1HC.APIVersion = hcov1.APIVersion
	v1HC.Kind = "HyperConverged"

	v1Bytes, err := yaml.Marshal(v1HC)
	if err != nil {
		return nil, false, err
	}

	// drop the status field if wasn't in the v1beta1 object
	if !hasStatus {
		idxes := statusRe.FindAllIndex(v1Bytes, -1)
		if len(idxes) > 0 {
			idx := idxes[len(idxes)-1][0]
			v1Bytes = v1Bytes[:idx]
		}
	}

	// drop new line if wasn't in the original v1beta1 object
	if obj[len(obj)-1] != '\n' {
		v1Bytes = bytes.TrimSuffix(bytes.TrimSuffix(v1Bytes, []byte{'\n'}), []byte{'\r'})
	}

	if bytes.HasPrefix(obj, []byte("---")) {
		b := bytes.NewBuffer([]byte("---"))
		fmt.Fprintln(b)
		v1Bytes = append(b.Bytes(), v1Bytes...)
	}

	return v1Bytes, true, nil
}

func writeObject(obj []byte, outBuff io.Writer) error {
	_, err := outBuff.Write(obj)
	return err
}

var (
	longInFile    string
	longOutFile   string
	inplaceUpdate = false
)

const helpTextTplt = `The %[1]s tool converts v1beta1 HyperConverged objects in manifest yaml file, to be in v1 API format.
The v1beta1 API version of the HyperConverged kind is deprecated. This tool
is used for converting existing yaml files that include v1beta1 HyperConverged objects,
to the newer and supported v1 API.

The file must be a valid yaml file. The file may include multiple yaml objects, separated by '---'
lines, and the tool will only convert the v1beta1 HyperConverged objects, ignoring v1 HyperConverged
objects or any other object type, by just writing them back, with no change.

Examples:

  Reading from the standard input, writing to the standard output:

    cat my_v1beta1_hco_file.yaml | %[1]s > my_v1_hco_file.yaml


  Reading from a file, writing to a new file:

    %[1]s --infile=my_v1beta1_hco_file.yaml --outfile=my_v1_hco_file.yaml


  Converting a file inplace:

    %[1]s -r --infile=my_hco_file.yaml


`

func parseFlags() {
	flag.StringVar(&longInFile, "infile", "", "the v1beta1 HyperConverged manifest yaml input file; if omitted, trying to read from the standard input")
	i := flag.String("i", "", "the short format of the -infile flag")
	flag.StringVar(&longOutFile, "outfile", "", "the v1 HyperConverged manifest yaml output file; if omitted, trying to writing to the standard output")
	o := flag.String("o", "", "the short format of the -outfile flag")
	replace := flag.Bool("r", false, "replace the v1beta1 HyperConverged object in the original file, with the converted v1 Format; must be\nused with the -infile (or -i) flag; can't be use with -outfile (or -o)")

	cmd := os.Args[0]
	if cmdIdx := strings.LastIndexByte(cmd, os.PathSeparator); cmdIdx > 0 {
		cmd = cmd[cmdIdx+1:]
	}

	printFlags := func() {
		fmt.Fprintf(flag.CommandLine.Output(), "%s command line flags:\n", cmd)
		flag.PrintDefaults()
	}

	flag.Usage = func() {
		fmt.Fprintf(flag.CommandLine.Output(), helpTextTplt, cmd)
		printFlags()
	}

	exitWithMessage := func(msg string) {
		fmt.Fprintln(flag.CommandLine.Output(), msg)
		fmt.Fprintln(flag.CommandLine.Output())
		printFlags()

		os.Exit(1)
	}

	flag.Parse()
	if *i != "" {
		if longInFile != "" && longInFile != *i {
			exitWithMessage("only one of -i or -infile can be set")
		}

		longInFile = *i
	}

	if *o != "" {
		if longOutFile != "" && longOutFile != *o {
			exitWithMessage("only one of -o or -outfile can be set")
		}

		longOutFile = *o
	}

	if *replace {
		if longOutFile != "" {
			exitWithMessage("can't use -r with -outfile (or -o)")
		}

		if longInFile == "" {
			exitWithMessage("must specify a file name with the -infile (or -i) flag, when using -r")
		}

		inplaceUpdate = true
	}
}

func writeToFile(outBuff io.Reader) error {
	if inplaceUpdate {
		longOutFile = longInFile
	}

	if longOutFile == "" {
		_, err := io.Copy(os.Stdout, outBuff)
		return err
	}

	err := canWriteToDest()
	if err != nil {
		return err
	}

	const defaultMode = os.FileMode(0644)

	mod := getFileMode(longOutFile, defaultMode)
	if mod == 0 {
		oldUmask := syscall.Umask(0) // only way to get the umask
		syscall.Umask(oldUmask)      // restore it
		mod = defaultMode &^ os.FileMode(oldUmask)
	}

	outfile, err := os.CreateTemp(path.Dir(longOutFile), "*.yaml")
	if err != nil {
		return fmt.Errorf("failed to open a temporary file for writing; %w", err)
	}

	defer func() {
		err := os.Remove(outfile.Name())
		if err != nil && !os.IsNotExist(err) {
			fmt.Fprintf(os.Stderr, "failed to remove temporary file for writing; %v\n", err)
		}
	}()

	if err = writeRealFile(outfile, outBuff); err != nil {
		return err
	}

	err = os.Chmod(outfile.Name(), mod)
	if err != nil {
		fmt.Fprintf(os.Stderr, "WARNING: unable to set the output file mode: %v; using the default of %v\n", err, mod)
	}

	if err = os.Rename(outfile.Name(), longOutFile); err != nil {
		return fmt.Errorf("failed to write to %s; %w", longOutFile, err)
	}

	return nil
}

func canWriteToDest() error {
	stat, err := os.Lstat(longOutFile)
	if err != nil {
		if !os.IsNotExist(err) {
			return fmt.Errorf("can't write to %s: %v", longOutFile, err)
		}
	} else {
		if !stat.Mode().IsRegular() {
			return fmt.Errorf("%s is not a regular file (it's %v); this tool only allows writing to regular files", longOutFile, stat.Mode())
		}
	}

	f, err := os.OpenFile(longOutFile, os.O_WRONLY, 0)
	if err != nil {
		if !os.IsNotExist(err) {
			return fmt.Errorf("can't write to %s: %v", longOutFile, err)
		}

		return nil
	}

	f.Close()

	return nil
}

func writeRealFile(outfile *os.File, outBuff io.Reader) error {
	if _, err := io.Copy(outfile, outBuff); err != nil {
		if cerr := outfile.Close(); cerr != nil {
			fmt.Fprintf(os.Stderr, "failed to write to %s: %v", longOutFile, cerr)
		}

		return fmt.Errorf("failed to write the output; %w", err)
	}

	return outfile.Close()
}

func getInput() (io.Reader, error) {
	var (
		infile io.Reader = os.Stdin
		err    error
	)

	if longInFile != "" {
		infile, err = os.Open(longInFile)
		if err != nil {
			return nil, fmt.Errorf("failed to read input; %w", err)
		}
	}

	return infile, nil
}

func getFileMode(fileName string, defaultMode os.FileMode) os.FileMode {
	s, err := os.Stat(fileName)
	if err != nil {
		if !os.IsNotExist(err) {
			fmt.Fprintf(os.Stderr, "WARNING: unable to get the file mode for %s: %v; using the default of %v\n", fileName, err, defaultMode)
		}
	} else {
		return s.Mode()
	}

	return 0
}
