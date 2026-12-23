// proto_layout 只整理维护Proto的位置和注释，配合原有make gen-rpc执行。
package main

import (
	"fmt"
	"os"
	"regexp"
	"strings"
)

var (
	messageBlock = regexp.MustCompile(`(?m)(?:^//[^\n]*\n)*^message ([A-Za-z][A-Za-z0-9_]*) \{[^}]*\}\n*`) // 维护消息没有嵌套定义。
	rpcBlock     = regexp.MustCompile(`(?m)(?:^  //[^\n]*\n)*^  rpc ([A-Za-z][A-Za-z0-9_]*)[^\n]*;\n*`)    // 保留接口说明和分组。
	coreService  = regexp.MustCompile(`(?ms)^service Core \{.*?^\}`)                                       // 仍使用原Core服务。
)

// main 先在内存校验并整理，成功后才覆盖主Proto；不改字段、编号、接口或其他业务定义。
func main() {
	if err := arrangeMaintenance(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// arrangeMaintenance 从维护源文件取回注释，将消息放在Core服务前、接口放在服务末尾。
func arrangeMaintenance() error {
	mainPath := "rpc/core.proto" // 从Core仓库根目录运行，沿用原生成入口。
	data, err := os.ReadFile(mainPath)
	if err != nil {
		return err
	}
	source, err := os.ReadFile("rpc/desc/maintenance.proto")
	if err != nil {
		return err
	}
	messages := messageBlock.FindAllStringSubmatch(string(source), -1) // 只收集维护自己的消息。
	methods := rpcBlock.FindAllStringSubmatch(string(source), -1)      // 保持维护源文件里的接口顺序。
	if len(messages) == 0 || len(methods) != 3 {
		return fmt.Errorf("维护Proto结构不符合预期，未整理主文件")
	}
	updated, err := removeOwned(string(data), messageBlock, messages)
	if err != nil {
		return err
	}
	service := coreService.FindString(updated)
	if service == "" {
		return fmt.Errorf("没有找到原Core服务，未整理主文件")
	}
	cleaned, err := removeOwned(service, rpcBlock, methods)
	if err != nil {
		return err
	}
	// 只移走维护接口；别人原有接口的内容和相对顺序保持不变。
	cleaned = strings.TrimSpace(strings.TrimSuffix(cleaned, "}")) + "\n\n"
	for _, method := range methods {
		cleaned += strings.TrimRight(method[0], "\n") + "\n\n"
	}
	var definitions strings.Builder
	for _, message := range messages {
		definitions.WriteString(strings.TrimRight(message[0], "\n") + "\n\n")
	}
	updated = strings.Replace(updated, service, definitions.String()+strings.TrimRight(cleaned, "\n")+"\n}", 1)
	// 前面全部校验成功后才写入；生成步骤失败时由make停止，不继续生成不完整结果。
	return os.WriteFile(mainPath, []byte(updated), 0644)
}

// removeOwned 只移除源文件列出的维护定义；缺失或重复时失败，避免误删其他定义。
func removeOwned(text string, pattern *regexp.Regexp, owned [][]string) (string, error) {
	wanted := make(map[string]int, len(owned)) // 以消息名或方法名精确匹配，不靠出现位置判断归属。
	for _, item := range owned {
		wanted[item[1]] = 0
	}
	result := pattern.ReplaceAllStringFunc(text, func(block string) string {
		name := pattern.FindStringSubmatch(block)[1]
		if _, ok := wanted[name]; !ok {
			return block
		}
		wanted[name]++
		return ""
	})
	for name, count := range wanted {
		if count != 1 {
			return "", fmt.Errorf("维护定义%s出现%d次，未整理主文件", name, count)
		}
	}
	return result, nil
}
