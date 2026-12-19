package backend

import (
	"archive/zip"
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	goruntime "runtime"
	"sort"
	"strings"
	"sync"
	"time"

	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

// SelectIPA 打开文件选择器并返回用户选择的 IPA 绝对路径。
func (a *App) SelectIPA() (string, error) {
	return wailsruntime.OpenFileDialog(a.ctx, wailsruntime.OpenDialogOptions{
		Title: "选择要安装的 IPA 文件",
		Filters: []wailsruntime.FileFilter{
			{DisplayName: "IPA 安装包 (*.ipa)", Pattern: "*.ipa"},
		},
	})
}

// ListDevices 返回当前通过 USB 或网络连接且能被 go-ios 识别的苹果设备。
func (a *App) ListDevices() ([]DeviceInfo, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	output, err := a.runIOSTool(ctx, "list", "--details")
	if err != nil {
		// 若获取详情失败（常见于锁屏休眠或会话超时），尝试 pair 握手激活并重试
		_, _ = a.runIOSToolInternal(ctx, true, "pair")
		if retryOutput, retryErr := a.runIOSTool(ctx, "list", "--details"); retryErr == nil {
			output = retryOutput
			err = nil
		} else {
			// 若依然无法获取详情，尝试降级为基础设备列表（仅通过 USB 管道枚举 UDID）
			if fallbackOutput, fallbackErr := a.runIOSTool(ctx, "list"); fallbackErr == nil {
				output = fallbackOutput
				err = nil
			}
		}
	}
	if err != nil {
		return nil, friendlyDeviceToolError(err)
	}

	devices, err := parseDeviceList(output)
	if err != nil {
		return nil, fmt.Errorf("解析设备列表失败: %w", err)
	}

	// 进一步并发查询每台设备的真实个性化名称（如 "王铮的iPad"、"张三的 iPhone"）
	var wg sync.WaitGroup
	for i := range devices {
		if devices[i].UDID == "" {
			continue
		}
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			devCtx, devCancel := context.WithTimeout(ctx, 3*time.Second)
			defer devCancel()
			if realName := a.queryDeviceName(devCtx, devices[idx].UDID); realName != "" {
				devices[idx].Name = realName
			}
		}(i)
	}
	wg.Wait()
	sort.Slice(devices, func(i, j int) bool {
		return strings.ToLower(devices[i].Name) < strings.ToLower(devices[j].Name)
	})

	if len(devices) == 0 {
		a.emitLog("未发现可用苹果设备，请确认设备已解锁并信任此电脑。")
	}
	return devices, nil
}

// InstallIPA 将指定 IPA 安装到目标设备。IPA 必须具有可供该设备使用的有效签名。
func (a *App) InstallIPA(ipaPath, udid string) (InstallResult, error) {
	absolutePath, err := validateIPAPath(ipaPath)
	if err != nil {
		return InstallResult{}, err
	}
	udid = strings.TrimSpace(udid)
	if udid == "" {
		return InstallResult{}, fmt.Errorf("请选择要安装的苹果设备")
	}

	ctx, cleanup, err := a.startInstallCommandContext()
	if err != nil {
		return InstallResult{}, err
	}
	defer cleanup()

	a.emitLog("正在校验 IPA 完整性...")
	reader, err := zip.OpenReader(absolutePath)
	if err != nil {
		return InstallResult{}, fmt.Errorf("IPA 文件结构损坏: %w", err)
	}
	verifyErr := verifyZIPEntriesContext(ctx, reader.File)
	_ = reader.Close()
	if verifyErr != nil {
		if ctx.Err() != nil {
			return InstallResult{}, fmt.Errorf("已取消安装")
		}
		return InstallResult{}, fmt.Errorf("IPA 完整性校验失败: %w", verifyErr)
	}

	a.emitLog(fmt.Sprintf("开始安装 IPA 到设备 %s: %s（请保持设备屏幕处于点亮解锁状态，切勿息屏休眠）", udid, absolutePath))
	output, err := a.runIOSTool(ctx, "install", "--path="+absolutePath, "--udid="+udid)
	if err != nil {
		if ctx.Err() != nil {
			return InstallResult{}, fmt.Errorf("已取消安装")
		}
		return InstallResult{}, friendlyDeviceToolError(err)
	}

	a.emitLog("IPA 安装完成。")
	return InstallResult{
		Success: true,
		Message: "IPA 已成功安装到设备",
		Output:  strings.TrimSpace(output),
	}, nil
}

func iosToolBinaryNameForOS(goos string) string {
	if goos == "windows" {
		return "ios.exe"
	}
	return "ios"
}

func slashCleanDir(p string) string {
	return path.Dir(strings.ReplaceAll(p, `\`, "/"))
}

func joinOSPath(goos string, elems ...string) string {
	cleaned := make([]string, len(elems))
	for i, elem := range elems {
		cleaned[i] = strings.ReplaceAll(elem, `\`, "/")
	}
	joined := path.Join(cleaned...)
	if goos == "windows" {
		return strings.ReplaceAll(joined, "/", `\`)
	}
	return joined
}

func iosToolCandidatePaths(exePath, cwd, goos string) []string {
	binName := iosToolBinaryNameForOS(goos)
	var candidates []string

	if exePath != "" {
		dir := slashCleanDir(exePath)
		if goos == "darwin" {
			contentsDir := slashCleanDir(dir)
			candidates = append(candidates,
				joinOSPath(goos, contentsDir, "Resources", "tools", binName),
				joinOSPath(goos, contentsDir, "Resources", binName),
			)
		}
		candidates = append(candidates,
			joinOSPath(goos, dir, "tools", binName),
			joinOSPath(goos, dir, "bin", binName),
			joinOSPath(goos, dir, binName),
		)
	}

	if cwd != "" {
		candidates = append(candidates,
			joinOSPath(goos, cwd, "tools", binName),
			joinOSPath(goos, cwd, "bin", binName),
			joinOSPath(goos, cwd, binName),
		)
	}

	if goos == "darwin" {
		candidates = append(candidates, "/opt/homebrew/bin/ios", "/usr/local/bin/ios")
	}
	return candidates
}

// resolveIOSToolPath 查找随应用放置在 tools 目录、bin 目录、同目录或系统已安装的 go-ios 设备工具。
func (a *App) resolveIOSToolPath() string {
	exePath, _ := os.Executable()
	cwd, _ := os.Getwd()
	for _, candidate := range iosToolCandidatePaths(exePath, cwd, goruntime.GOOS) {
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			return candidate
		}
	}

	binName := iosToolBinaryNameForOS(goruntime.GOOS)
	if candidate, err := exec.LookPath(binName); err == nil {
		return candidate
	}
	return binName
}

// runIOSTool 执行 go-ios 命令，并将标准输出和错误输出转发到现有日志面板。
func (a *App) runIOSTool(ctx context.Context, args ...string) (string, error) {
	return a.runIOSToolInternal(ctx, false, args...)
}

// runIOSToolInternal 执行 go-ios 命令。当 silent 为 true 时，不向日志面板输出日常内部调用日志（如查询设备名）。
func (a *App) runIOSToolInternal(ctx context.Context, silent bool, args ...string) (string, error) {
	executable := a.resolveIOSToolPath()
	if _, err := os.Stat(executable); err != nil {
		message := fmt.Sprintf("未找到设备安装工具 %s，请确认程序目录中已包含 tools/%s", executable, iosToolBinaryNameForOS(goruntime.GOOS))
		if !silent {
			a.emitLog(message)
		}
		return "", fmt.Errorf("%s", message)
	}

	if !silent {
		displayArgs := make([]string, len(args))
		for index, arg := range args {
			if strings.ContainsAny(arg, " \t") {
				displayArgs[index] = fmt.Sprintf("%q", arg)
			} else {
				displayArgs[index] = arg
			}
		}
		a.emitLog(fmt.Sprintf("> ios %s", strings.Join(displayArgs, " ")))
	}

	command := exec.CommandContext(ctx, executable, args...)
	setSysProcAttr(command)
	stdoutPipe, err := command.StdoutPipe()
	if err != nil {
		return "", err
	}
	stderrPipe, err := command.StderrPipe()
	if err != nil {
		return "", err
	}
	if err := command.Start(); err != nil {
		return "", err
	}

	var stdoutLines []string
	var stderrLines []string
	var waitGroup sync.WaitGroup
	waitGroup.Add(2)
	go func() {
		defer waitGroup.Done()
		scanner := bufio.NewScanner(stdoutPipe)
		scanner.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)
		for scanner.Scan() {
			line := scanner.Text()
			stdoutLines = append(stdoutLines, line)
			if !silent {
				a.emitLog(line)
			}
		}
		_, _ = io.Copy(io.Discard, stdoutPipe)
	}()
	go func() {
		defer waitGroup.Done()
		scanner := bufio.NewScanner(stderrPipe)
		scanner.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)
		for scanner.Scan() {
			line := scanner.Text()
			stderrLines = append(stderrLines, line)
			if !silent {
				a.emitLog("[go-ios] " + line)
			}
		}
		_, _ = io.Copy(io.Discard, stderrPipe)
	}()

	waitGroup.Wait()
	commandErr := command.Wait()
	stdout := strings.Join(stdoutLines, "\n")
	stderr := strings.Join(stderrLines, "\n")
	if commandErr != nil {
		if strings.TrimSpace(stderr) != "" {
			return stdout, fmt.Errorf("%s", strings.TrimSpace(stderr))
		}
		return stdout, commandErr
	}
	return stdout, nil
}

// queryDeviceName 通过 go-ios devicename 获取设备由用户自定义的真实名称（如 "王铮的iPad"）。
func (a *App) queryDeviceName(ctx context.Context, udid string) string {
	if strings.TrimSpace(udid) == "" {
		return ""
	}
	output, err := a.runIOSToolInternal(ctx, true, "devicename", "--udid="+udid)
	if err != nil {
		return ""
	}
	return parseDeviceName(output)
}

// parseDeviceName 解析 go-ios devicename 命令返回的 JSON 数据。
func parseDeviceName(output string) string {
	lines := strings.Split(output, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimSpace(lines[i])
		if !strings.HasPrefix(line, "{") {
			continue
		}
		var payload struct {
			DeviceName string `json:"devicename"`
			Name       string `json:"name"`
		}
		if err := json.Unmarshal([]byte(line), &payload); err == nil {
			candidate := strings.TrimSpace(payload.DeviceName)
			if candidate == "" {
				candidate = strings.TrimSpace(payload.Name)
			}
			if candidate != "" && !strings.EqualFold(candidate, "iPhone OS") {
				return candidate
			}
		}
	}
	return ""
}

// parseDeviceList 将 go-ios 的 JSON 输出转换为前端使用的稳定设备模型。
func parseDeviceList(output string) ([]DeviceInfo, error) {
	var envelope struct {
		DeviceList []json.RawMessage `json:"deviceList"`
	}
	trimmed := strings.TrimSpace(output)
	if err := json.Unmarshal([]byte(trimmed), &envelope); err != nil {
		parsed := false
		lines := strings.Split(trimmed, "\n")
		for i := len(lines) - 1; i >= 0; i-- {
			line := strings.TrimSpace(lines[i])
			if !strings.HasPrefix(line, "{") || !strings.Contains(line, `"deviceList"`) {
				continue
			}
			var candidate struct {
				DeviceList []json.RawMessage `json:"deviceList"`
			}
			if lineErr := json.Unmarshal([]byte(line), &candidate); lineErr == nil && candidate.DeviceList != nil {
				envelope = candidate
				parsed = true
				break
			}
		}
		if !parsed {
			return nil, err
		}
	}

	devices := make([]DeviceInfo, 0, len(envelope.DeviceList))
	seen := make(map[string]struct{}, len(envelope.DeviceList))
	for _, rawDevice := range envelope.DeviceList {
		var value any
		if err := json.Unmarshal(rawDevice, &value); err != nil {
			return nil, err
		}

		// 若直接为字符串（例如 ios list 输出的纯 UDID 数组）
		if udidStr, ok := value.(string); ok && strings.TrimSpace(udidStr) != "" {
			udid := strings.TrimSpace(udidStr)
			if _, exists := seen[udid]; !exists {
				seen[udid] = struct{}{}
				devices = append(devices, DeviceInfo{
					UDID:           udid,
					Name:           "已连接设备 (请点亮并解锁屏幕)",
					ProductType:    "iOS 设备",
					ProductVersion: "已锁定",
					ConnectionType: "USB",
				})
			}
			continue
		}

		udid := findJSONString(value, "serialNumber", "udid", "uniqueDeviceID", "identifier")
		if udid == "" {
			continue
		}
		if _, exists := seen[udid]; exists {
			continue
		}
		seen[udid] = struct{}{}

		// 提取设备名称：注意 Apple lockdown 协议中的 ProductName 通常是固定的 "iPhone OS"，不能误当作设备名称
		name := findJSONString(value, "deviceName", "name")
		if strings.EqualFold(name, "iPhone OS") {
			name = ""
		}
		if name == "" {
			productName := findJSONString(value, "productName")
			if productName != "" && !strings.EqualFold(productName, "iPhone OS") {
				name = productName
			}
		}

		rawProductType := strings.TrimSpace(findJSONString(value, "productType", "modelNumber", "hardwareModel"))
		if rawProductType == "" {
			rawProductType = "iOS 设备"
		}

		if name == "" {
			name = rawProductType
		}
		if name == "" {
			name = "Apple 设备"
		}

		devices = append(devices, DeviceInfo{
			UDID:           udid,
			Name:           name,
			ProductType:    rawProductType,
			ProductVersion: findJSONString(value, "productVersion", "osVersion", "version"),
			ConnectionType: normalizeDeviceConnectionType(findJSONString(value, "connectionType", "connection")),
		})
	}

	sort.Slice(devices, func(i, j int) bool {
		return strings.ToLower(devices[i].Name) < strings.ToLower(devices[j].Name)
	})
	return devices, nil
}

func normalizeDeviceConnectionType(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "network", "wifi", "wi-fi", "wireless":
		return "Wi-Fi"
	case "usb":
		return "USB"
	default:
		return strings.TrimSpace(value)
	}
}

// findJSONString 按候选字段优先级递归查找 JSON 字符串，兼容 go-ios 不同版本的嵌套结构。
func findJSONString(value any, candidateKeys ...string) string {
	for _, candidate := range candidateKeys {
		if result := findJSONStringByKey(value, candidate); result != "" {
			return result
		}
	}
	return ""
}

// findJSONStringByKey 在任意嵌套 JSON 值中查找指定字段的非空字符串值。
func findJSONStringByKey(value any, candidateKey string) string {
	switch typed := value.(type) {
	case map[string]any:
		for key, child := range typed {
			if strings.EqualFold(key, candidateKey) {
				if text, ok := child.(string); ok {
					return strings.TrimSpace(text)
				}
			}
		}
		for _, child := range typed {
			if result := findJSONStringByKey(child, candidateKey); result != "" {
				return result
			}
		}
	case []any:
		for _, child := range typed {
			if result := findJSONStringByKey(child, candidateKey); result != "" {
				return result
			}
		}
	}
	return ""
}

// validateIPAPath 校验 IPA 路径并返回规范化的绝对路径。
func validateIPAPath(ipaPath string) (string, error) {
	ipaPath = strings.TrimSpace(ipaPath)
	if ipaPath == "" {
		return "", fmt.Errorf("请选择要安装的 IPA 文件")
	}
	absolutePath, err := filepath.Abs(ipaPath)
	if err != nil {
		return "", fmt.Errorf("无法解析 IPA 路径: %w", err)
	}
	if !strings.EqualFold(filepath.Ext(absolutePath), ".ipa") {
		return "", fmt.Errorf("所选文件不是 IPA 安装包")
	}
	fileInfo, err := os.Stat(absolutePath)
	if err != nil {
		return "", fmt.Errorf("无法访问 IPA 文件: %w", err)
	}
	if fileInfo.IsDir() {
		return "", fmt.Errorf("所选路径不是 IPA 文件")
	}
	return absolutePath, nil
}

var lockedWordPattern = regexp.MustCompile(`\blocked\b`)

// friendlyDeviceToolError 将常见的设备通信错误转换为可操作的中文提示。
func friendlyDeviceToolError(err error) error {
	message := strings.TrimSpace(err.Error())
	lowerMessage := strings.ToLower(message)
	switch {
	case strings.Contains(lowerMessage, "invalidhostid"),
		strings.Contains(lowerMessage, "startsession failed"),
		strings.Contains(lowerMessage, "not trusted"):
		return fmt.Errorf("设备尚未信任此电脑或配对失效。请解锁手机屏幕，若弹出「要信任此电脑吗？」请点击「信任」并输入锁屏密码后重试；若未弹出提示，可尝试重新拔插数据线")
	case strings.Contains(lowerMessage, "no device"), strings.Contains(lowerMessage, "device not found"):
		return fmt.Errorf("未找到目标设备，请确认 USB 已连接，或设备与电脑处于同一 Wi-Fi 且已开启无线连接；同时保持设备解锁并信任此电脑")
	case strings.Contains(lowerMessage, "password protected") || lockedWordPattern.MatchString(lowerMessage):
		return fmt.Errorf("设备处于锁屏或息屏休眠状态，请点亮并解锁设备屏幕后重试")
	case strings.Contains(lowerMessage, "not paired"),
		strings.Contains(lowerMessage, "pairing"),
		strings.Contains(lowerMessage, "pair record"),
		strings.Contains(lowerMessage, "pairrecord"),
		strings.Contains(lowerMessage, "could not pair"),
		strings.Contains(lowerMessage, "trust"):
		return fmt.Errorf("设备尚未信任此电脑，请在设备上完成信任操作后重试")
	case strings.Contains(lowerMessage, "invalid signature"), strings.Contains(lowerMessage, "applicationverificationfailed"):
		return fmt.Errorf("IPA 签名无效或不适用于此设备: %s", message)
	case strings.Contains(lowerMessage, "exit status 1"):
		return fmt.Errorf("设备连接中断或已息屏锁屏。请点亮并解锁设备屏幕后重新刷新（原始错误: %s）", message)
	default:
		return fmt.Errorf("%s", message)
	}
}
