# The hco-api-converter Tool
The hco-api-converter tool converts `v1beta1` HyperConverged objects in manifest yaml files, to be in the
API `v1` format.

The `v1beta1` API version of the `HyperConverged` kind is deprecated. This tool
is used for converting existing yaml files that include `v1beta1` HyperConverged objects,
to the newer and supported `v1` API.

The tool supports multi-object yaml files. It ignores any non `v1beta1` `HyperConverged` object (e.g. a 
`v1` `HyperConverged` object, or objects in any other kind or format), and will not modify them.

## Installation
### Pre Requisite
The tool is written in go (golang). go compiler version v1.27 or highere is required to build it.
Download the go toolset from https://go.dev/doc/install, and follow the installation instructions

### Building the Tool
After copying or cloning the
[github.com/kubevirt/hyperconverged-cluster-operator](https://github.com/kubevirt/hyperconverged-cluster-operator)
repository, run
```shell
make build-hco-api-converter
```
Then find the new `hco-api-converter` tool binary under the `_out/` directory

## Usage
### Examples

#### Reading from the standard input, writing to the standard output
```shell
hco-api-converter < my_v1beta1_hco_file.yaml > my_v1_hco_file.yaml
```

#### Reading from a file, writing to a new file
```shell
hco-api-converter --infile=my_v1beta1_hco_file.yaml --outfile=my_v1_hco_file.yaml
```
or
```shell
hco-api-converter -i my_v1beta1_hco_file.yaml -o my_v1_hco_file.yaml
```

#### Converting a file inplace (converting the file itself)
```shell
hco-api-converter -r --infile=my_hco_file.yaml
```

### hco-api-converter Command Line Flags
* `-infile` `string` the v1beta1 HyperConverged manifest yaml input file; if omitted, reading from
  the standard input
* `-i` `string` the short format of the `-infile` flag
* `-outfile` `string` the v1 HyperConverged manifest yaml output file; if omitted, writing to the
  standard output
* `-o` `string` the short format of the `-outfile` flag
* `-r` replace the v1beta1 HyperConverged object in the original file, with the converted v1 Format; 
  must be used with the `-infile` (or `-i`) flag; can't be used with `-outfile` (or `-o`)
