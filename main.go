package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

type validationError struct {
	file    string
	line    int // 0 means no line number
	message string
}

func (e validationError) String() string {
	if e.line > 0 {
		return fmt.Sprintf("%s:%d %s", e.file, e.line, e.message)
	}
	return fmt.Sprintf("%s: %s", e.file, e.message)
}

type validator struct {
	fileName string
	errors   []validationError
}

func (v *validator) addError(line int, msg string) {
	v.errors = append(v.errors, validationError{
		file:    v.fileName,
		line:    line,
		message: msg,
	})
}

func (v *validator) requiredError(field string) {
	v.errors = append(v.errors, validationError{
		file:    v.fileName,
		message: fmt.Sprintf("%s is required", field),
	})
}

func (v *validator) requiredErrorAt(line int, field string) {
	v.addError(line, fmt.Sprintf("%s is required", field))
}

func (v *validator) typeError(line int, field, typ string) {
	v.addError(line, fmt.Sprintf("%s must be %s", field, typ))
}

func (v *validator) unsupportedError(line int, field, value string) {
	v.addError(line, fmt.Sprintf("%s has unsupported value '%s'", field, value))
}

func (v *validator) formatError(line int, field, value string) {
	v.addError(line, fmt.Sprintf("%s has invalid format '%s'", field, value))
}

func (v *validator) rangeError(line int, field string) {
	v.addError(line, fmt.Sprintf("%s value out of range", field))
}

// findKey finds a key-value pair in a mapping node.
// Returns the key node and value node, or nil, nil if not found.
func findKey(mapping *yaml.Node, key string) (keyNode, valNode *yaml.Node) {
	if mapping == nil || mapping.Kind != yaml.MappingNode {
		return nil, nil
	}
	for i := 0; i < len(mapping.Content)-1; i += 2 {
		if mapping.Content[i].Value == key {
			return mapping.Content[i], mapping.Content[i+1]
		}
	}
	return nil, nil
}

func (v *validator) validatePod(root *yaml.Node) {
	if root.Kind == 0 || root.Kind != yaml.DocumentNode || len(root.Content) == 0 {
		v.requiredError("apiVersion")
		v.requiredError("kind")
		v.requiredError("metadata")
		v.requiredError("spec")
		return
	}

	doc := root.Content[0]
	if doc.Kind != yaml.MappingNode {
		v.requiredError("apiVersion")
		v.requiredError("kind")
		v.requiredError("metadata")
		v.requiredError("spec")
		return
	}

	// apiVersion — required, must be "v1"
	_, apiVersionVal := findKey(doc, "apiVersion")
	if apiVersionVal == nil {
		v.requiredError("apiVersion")
	} else if apiVersionVal.Kind != yaml.ScalarNode || apiVersionVal.Tag != "!!str" {
		v.typeError(apiVersionVal.Line, "apiVersion", "string")
	} else if apiVersionVal.Value != "v1" {
		v.unsupportedError(apiVersionVal.Line, "apiVersion", apiVersionVal.Value)
	}

	// kind — required, must be "Pod"
	_, kindVal := findKey(doc, "kind")
	if kindVal == nil {
		v.requiredError("kind")
	} else if kindVal.Kind != yaml.ScalarNode || kindVal.Tag != "!!str" {
		v.typeError(kindVal.Line, "kind", "string")
	} else if kindVal.Value != "Pod" {
		v.unsupportedError(kindVal.Line, "kind", kindVal.Value)
	}

	// metadata — required, ObjectMeta
	_, metadataVal := findKey(doc, "metadata")
	if metadataVal == nil {
		v.requiredError("metadata")
	} else if metadataVal.Kind != yaml.MappingNode {
		v.typeError(metadataVal.Line, "metadata", "mapping")
	} else {
		v.validateMetadata(metadataVal)
	}

	// spec — required, PodSpec
	_, specVal := findKey(doc, "spec")
	if specVal == nil {
		v.requiredError("spec")
	} else if specVal.Kind != yaml.MappingNode {
		v.typeError(specVal.Line, "spec", "mapping")
	} else {
		v.validateSpec(specVal)
	}
}

func (v *validator) validateMetadata(node *yaml.Node) {
	// name — required, string
	_, nameVal := findKey(node, "name")
	if nameVal == nil {
		v.requiredError("name")
	} else if nameVal.Kind != yaml.ScalarNode || nameVal.Tag != "!!str" {
		v.typeError(nameVal.Line, "name", "string")
	} else if nameVal.Value == "" {
		v.requiredErrorAt(nameVal.Line, "name")
	}

	// namespace — optional, string
	_, nsVal := findKey(node, "namespace")
	if nsVal != nil {
		if nsVal.Kind != yaml.ScalarNode || nsVal.Tag != "!!str" {
			v.typeError(nsVal.Line, "namespace", "string")
		}
	}

	// labels — optional, map[string]string
	_, labelsVal := findKey(node, "labels")
	if labelsVal != nil {
		if labelsVal.Kind != yaml.MappingNode {
			v.typeError(labelsVal.Line, "labels", "mapping")
		} else {
			for i := 1; i < len(labelsVal.Content); i += 2 {
				val := labelsVal.Content[i]
				if val.Kind != yaml.ScalarNode || val.Tag != "!!str" {
					v.typeError(val.Line, "labels", "string")
				}
			}
		}
	}
}

func (v *validator) validateSpec(node *yaml.Node) {
	// os — optional, string, must be "linux" or "windows"
	_, osVal := findKey(node, "os")
	if osVal != nil {
		if osVal.Kind == yaml.ScalarNode {
			if osVal.Tag != "!!str" {
				v.typeError(osVal.Line, "os", "string")
			} else if osVal.Value != "linux" && osVal.Value != "windows" {
				v.unsupportedError(osVal.Line, "os", osVal.Value)
			}
		} else if osVal.Kind == yaml.MappingNode {
			v.validatePodOS(osVal)
		} else {
			v.typeError(osVal.Line, "os", "string")
		}
	}

	// containers — required, sequence of Container
	_, containersVal := findKey(node, "containers")
	if containersVal == nil {
		v.requiredError("containers")
	} else if containersVal.Kind != yaml.SequenceNode {
		v.typeError(containersVal.Line, "containers", "array")
	} else {
		for _, item := range containersVal.Content {
			if item.Kind == yaml.MappingNode {
				v.validateContainer(item)
			}
		}
	}
}

func (v *validator) validatePodOS(node *yaml.Node) {
	_, nameVal := findKey(node, "name")
	if nameVal == nil {
		v.requiredError("name")
	} else if nameVal.Kind != yaml.ScalarNode || nameVal.Tag != "!!str" {
		v.typeError(nameVal.Line, "name", "string")
	} else if nameVal.Value != "linux" && nameVal.Value != "windows" {
		v.unsupportedError(nameVal.Line, "name", nameVal.Value)
	}
}

var snakeCaseRegex = regexp.MustCompile(`^[a-z][a-z0-9]*(_[a-z0-9]+)*$`)

func isSnakeCase(s string) bool {
	return snakeCaseRegex.MatchString(s)
}

var imageRegex = regexp.MustCompile(`^registry\.bigbrother\.io/.+:.+$`)

func isValidImage(s string) bool {
	return imageRegex.MatchString(s)
}

var memoryRegex = regexp.MustCompile(`^\d+(Gi|Mi|Ki)$`)

func isValidMemory(s string) bool {
	return memoryRegex.MatchString(s)
}

func (v *validator) validateContainer(node *yaml.Node) {
	// name — required, string, snake_case
	_, nameVal := findKey(node, "name")
	if nameVal == nil {
		v.requiredError("name")
	} else if nameVal.Kind != yaml.ScalarNode || nameVal.Tag != "!!str" {
		v.typeError(nameVal.Line, "name", "string")
	} else if nameVal.Value == "" {
		v.requiredErrorAt(nameVal.Line, "name")
	} else if !isSnakeCase(nameVal.Value) {
		v.formatError(nameVal.Line, "name", nameVal.Value)
	}

	// image — required, string, registry.bigbrother.io with tag
	_, imageVal := findKey(node, "image")
	if imageVal == nil {
		v.requiredError("image")
	} else if imageVal.Kind != yaml.ScalarNode || imageVal.Tag != "!!str" {
		v.typeError(imageVal.Line, "image", "string")
	} else if imageVal.Value == "" {
		v.requiredErrorAt(imageVal.Line, "image")
	} else if !isValidImage(imageVal.Value) {
		v.formatError(imageVal.Line, "image", imageVal.Value)
	}

	// ports — optional, sequence of ContainerPort
	_, portsVal := findKey(node, "ports")
	if portsVal != nil {
		if portsVal.Kind != yaml.SequenceNode {
			v.typeError(portsVal.Line, "ports", "array")
		} else {
			for _, portItem := range portsVal.Content {
				if portItem.Kind == yaml.MappingNode {
					v.validateContainerPort(portItem)
				}
			}
		}
	}

	// readinessProbe — optional
	_, readinessVal := findKey(node, "readinessProbe")
	if readinessVal != nil {
		if readinessVal.Kind != yaml.MappingNode {
			v.typeError(readinessVal.Line, "readinessProbe", "mapping")
		} else {
			v.validateProbe(readinessVal)
		}
	}

	// livenessProbe — optional
	_, livenessVal := findKey(node, "livenessProbe")
	if livenessVal != nil {
		if livenessVal.Kind != yaml.MappingNode {
			v.typeError(livenessVal.Line, "livenessProbe", "mapping")
		} else {
			v.validateProbe(livenessVal)
		}
	}

	// resources — required
	_, resourcesVal := findKey(node, "resources")
	if resourcesVal == nil {
		v.requiredError("resources")
	} else if resourcesVal.Kind != yaml.MappingNode {
		v.typeError(resourcesVal.Line, "resources", "mapping")
	} else {
		v.validateResources(resourcesVal)
	}
}

func (v *validator) validateContainerPort(node *yaml.Node) {
	// containerPort — required, integer, 0 < x < 65536
	_, cpVal := findKey(node, "containerPort")
	if cpVal == nil {
		v.requiredError("containerPort")
	} else if cpVal.Kind != yaml.ScalarNode || cpVal.Tag != "!!int" {
		v.typeError(cpVal.Line, "containerPort", "int")
	} else {
		port, err := strconv.Atoi(cpVal.Value)
		if err != nil {
			v.typeError(cpVal.Line, "containerPort", "int")
		} else if port <= 0 || port >= 65536 {
			v.rangeError(cpVal.Line, "containerPort")
		}
	}

	// protocol — optional, string, TCP or UDP
	_, protocolVal := findKey(node, "protocol")
	if protocolVal != nil {
		if protocolVal.Kind != yaml.ScalarNode || protocolVal.Tag != "!!str" {
			v.typeError(protocolVal.Line, "protocol", "string")
		} else if protocolVal.Value != "TCP" && protocolVal.Value != "UDP" {
			v.unsupportedError(protocolVal.Line, "protocol", protocolVal.Value)
		}
	}
}

func (v *validator) validateProbe(node *yaml.Node) {
	// httpGet — required
	_, httpGetVal := findKey(node, "httpGet")
	if httpGetVal == nil {
		v.requiredError("httpGet")
	} else if httpGetVal.Kind != yaml.MappingNode {
		v.typeError(httpGetVal.Line, "httpGet", "mapping")
	} else {
		v.validateHTTPGet(httpGetVal)
	}
}

func (v *validator) validateHTTPGet(node *yaml.Node) {
	// path — required, string, must be absolute path
	_, pathVal := findKey(node, "path")
	if pathVal == nil {
		v.requiredError("path")
	} else if pathVal.Kind != yaml.ScalarNode || pathVal.Tag != "!!str" {
		v.typeError(pathVal.Line, "path", "string")
	} else if pathVal.Value == "" {
		v.requiredErrorAt(pathVal.Line, "path")
	} else if !strings.HasPrefix(pathVal.Value, "/") {
		v.formatError(pathVal.Line, "path", pathVal.Value)
	}

	// port — required, integer, 0 < x < 65536
	_, portVal := findKey(node, "port")
	if portVal == nil {
		v.requiredError("port")
	} else if portVal.Kind != yaml.ScalarNode || portVal.Tag != "!!int" {
		v.typeError(portVal.Line, "port", "int")
	} else {
		port, err := strconv.Atoi(portVal.Value)
		if err != nil {
			v.typeError(portVal.Line, "port", "int")
		} else if port <= 0 || port >= 65536 {
			v.rangeError(portVal.Line, "port")
		}
	}
}

func (v *validator) validateResources(node *yaml.Node) {
	// requests — optional
	_, requestsVal := findKey(node, "requests")
	if requestsVal != nil {
		if requestsVal.Kind != yaml.MappingNode {
			v.typeError(requestsVal.Line, "requests", "mapping")
		} else {
			v.validateResourceList(requestsVal)
		}
	}

	// limits — optional
	_, limitsVal := findKey(node, "limits")
	if limitsVal != nil {
		if limitsVal.Kind != yaml.MappingNode {
			v.typeError(limitsVal.Line, "limits", "mapping")
		} else {
			v.validateResourceList(limitsVal)
		}
	}
}

func (v *validator) validateResourceList(node *yaml.Node) {
	// cpu — optional, integer
	_, cpuVal := findKey(node, "cpu")
	if cpuVal != nil {
		if cpuVal.Kind != yaml.ScalarNode || cpuVal.Tag != "!!int" {
			v.typeError(cpuVal.Line, "cpu", "int")
		}
	}

	// memory — optional, string with format (Gi|Mi|Ki)
	_, memoryVal := findKey(node, "memory")
	if memoryVal != nil {
		if memoryVal.Kind != yaml.ScalarNode || memoryVal.Tag != "!!str" {
			v.typeError(memoryVal.Line, "memory", "string")
		} else if !isValidMemory(memoryVal.Value) {
			v.formatError(memoryVal.Line, "memory", memoryVal.Value)
		}
	}
}

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: yamlvalidator <file>")
		os.Exit(1)
	}

	filePath := os.Args[1]
	fileName := filepath.Base(filePath)

	content, err := os.ReadFile(filePath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "cannot read file: %v\n", err)
		os.Exit(1)
	}

	var root yaml.Node
	if err := yaml.Unmarshal(content, &root); err != nil {
		fmt.Fprintf(os.Stderr, "cannot unmarshal file content: %v\n", err)
		os.Exit(1)
	}

	v := &validator{fileName: fileName}
	v.validatePod(&root)

	if len(v.errors) > 0 {
		for _, e := range v.errors {
			fmt.Println(e.String())
		}
		os.Exit(1)
	}
}
