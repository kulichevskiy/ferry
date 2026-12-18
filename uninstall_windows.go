package main

import "errors"

func uninstallCLI(_ string, _ []string, _ options) ([]byte, int) {
	return response(nil, 2, errors.New("on Windows stop and uninstall the Ferry service as administrator, then remove the extracted executable after it exits. See ferry help uninstall"))
}
