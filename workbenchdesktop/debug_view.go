package workbenchdesktop

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"gmeter/internal/history"
	"gmeter/internal/requestimport"
	"gmeter/internal/workbench"

	"github.com/egoist/mygo/ui"
)

var requestMethods = []string{"GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS"}

func (a *App) debugView(c *ui.Context, t *ui.Theme) {
	if a.importOpen {
		a.importPanel(c, t)
	}
	ui.Scroll(c).Grow(1).Padding(18).Children(func() {
		ui.Column(c).Gap(14).MaxWidth(920).Children(func() {
			a.debugHeader(c, t)
			a.debugRequest(c, t)
			a.queryEditor(c, t)
			a.headerEditor(c, t)
			a.debugBody(c, t)
			a.debugResponse(c, t)
			a.environmentEditor(c, t)
			a.credentialEditor(c, t)
			a.diagnosticsView(c, t)
		})
	})
}

func (a *App) importPanel(c *ui.Context, t *ui.Theme) {
	ui.Column(c).Padding(12, 18).Gap(8).Background(t.Surface).Children(func() {
		ui.Text(c, "导入 cURL").Bold()
		ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
			area := ui.TextArea(c, &a.importText).Label("cURL 命令").Height(70).Grow(1)
			if area.Changed() {
				a.importError = ""
			}
			dialect := a.importDialect
			ui.Select(c, &dialect, []string{"Bash", "PowerShell"}).Label("命令类型").Width(140)
			a.importDialect = dialect
		})
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			if ui.Button(c, "确认导入").Clicked() {
				a.confirmImport()
			}
			if ui.Button(c, "取消导入").Clicked() {
				a.importOpen = false
				a.importError = ""
			}
			if a.importError != "" {
				ui.Text(c, a.importError).FontSize(12).TextColor(t.Danger)
			} else {
				ui.Text(c, "粘贴静态命令，确认后只生成草稿，不发送请求").FontSize(12).TextColor(t.TextMuted)
			}
		})
	})
}

func (a *App) confirmImport() {
	dialect := requestimport.DialectBash
	if a.importDialect == "PowerShell" {
		dialect = requestimport.DialectPowerShell
	}
	request, err := requestimport.ParseCurl(a.importText, dialect)
	if err != nil {
		a.importError = "导入失败：" + err.Error()
		return
	}
	request.ID = workbench.NewID()
	if strings.TrimSpace(request.Name) == "" {
		request.Name = "导入的请求"
	}
	a.draft = request
	a.savedID = ""
	a.draftDirty = true
	a.debugResult = nil
	a.importOpen = false
	a.importError = ""
	a.setStatus("cURL 已导入为草稿，尚未保存或发送", statusSuccess)
}

func (a *App) debugHeader(c *ui.Context, t *ui.Theme) {
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		name := ui.TextInput(c, &a.draft.Name).Label("请求名称").Grow(1)
		if name.Changed() {
			a.draftDirty = true
		}
		if ui.Button(c, "保存请求").Clicked() {
			a.saveDraft()
		}
		if ui.Button(c, "创建压测方案").Clicked() {
			a.requestCreatePlan()
		}
		if ui.Button(c, "删除请求").Clicked() {
			a.requestDeleteDraft()
		}
	})
	if a.savedID == "" || a.draftDirty {
		ui.Text(c, "当前是未保存草稿；保存不会自动发送，发送也不会覆盖已保存请求").
			FontSize(12).TextColor(t.TextMuted)
	}
	if len(a.draft.MissingFields) > 0 {
		ui.Text(c, "缺少字段："+strings.Join(a.draft.MissingFields, "、")).
			FontSize(12).TextColor(t.Warning)
	}
}

func (a *App) debugRequest(c *ui.Context, t *ui.Theme) {
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		method := a.draft.Method
		if method == "" {
			method = "GET"
		}
		ui.Select(c, &method, requestMethods).Label("请求方法").Width(120)
		if method != a.draft.Method {
			a.draft.Method = strings.ToUpper(method)
			a.draftDirty = true
		}
		url := ui.TextInput(c, &a.draft.URL).Label("URL").Grow(1)
		if url.Changed() {
			a.draftDirty = true
			a.debugResult = nil
		}
		if ui.Button(c, "发送").Disabled(a.debugSending).Clicked() {
			a.sendDebug()
		}
		if ui.Button(c, "导入 cURL").Clicked() {
			a.importOpen = true
			a.importError = ""
		}
	})
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		names, selected := a.environmentChoices()
		ui.Select(c, &selected, names).Label("调试环境").Width(240)
		if env := a.workspace.FindEnvironment(a.debugEnvID); env == nil || env.Name != selected {
			a.debugEnvID = a.environmentIDByName(selected)
		}
		if a.debugEnvID == "" {
			ui.Text(c, "相对地址需要选择环境").FontSize(12).TextColor(t.TextMuted)
		}
	})
}

func (a *App) environmentChoices() ([]string, string) {
	names := []string{"不使用环境"}
	selected := "不使用环境"
	for i := range a.workspace.Environments {
		env := &a.workspace.Environments[i]
		name := env.Name
		if name == "" {
			name = "环境 " + strconv.Itoa(i+1)
		}
		names = append(names, name)
		if env.ID == a.debugEnvID {
			selected = name
		}
	}
	return names, selected
}

func (a *App) environmentIDByName(name string) string {
	if name == "不使用环境" {
		return ""
	}
	for i := range a.workspace.Environments {
		env := &a.workspace.Environments[i]
		envName := env.Name
		if envName == "" {
			envName = "环境 " + strconv.Itoa(i+1)
		}
		if envName == name {
			return env.ID
		}
	}
	return ""
}

func (a *App) selectedEnvironment() *workbench.Environment {
	if a.debugEnvID == "" {
		return nil
	}
	env := a.workspace.FindEnvironment(a.debugEnvID)
	if env == nil {
		a.debugEnvID = ""
	}
	return env
}

func (a *App) queryEditor(c *ui.Context, t *ui.Theme) {
	ui.Column(c).Gap(6).Children(func() {
		ui.Text(c, "查询参数").FontSize(12).TextColor(t.TextMuted)
		for i := range a.draft.Query {
			index := i
			query := &a.draft.Query[index]
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				name := ui.TextInput(c, &query.Name).Label(fmt.Sprintf("查询参数 %d 名称", index+1)).Width(180)
				if name.Changed() {
					a.draftDirty = true
				}
				value := ui.TextInput(c, &query.Value).Label(fmt.Sprintf("查询参数 %d 值", index+1)).Grow(1)
				if value.Changed() {
					a.draftDirty = true
				}
				ui.Button(c, "✕").Label(fmt.Sprintf("删除查询参数 %d", index+1)).Padding(2, 8).OnClick(func() {
					a.draft.Query = append(a.draft.Query[:index], a.draft.Query[index+1:]...)
					a.draftDirty = true
				})
			})
		}
		if ui.Button(c, "添加查询参数").Clicked() {
			a.draft.Query = append(a.draft.Query, workbench.QueryParam{})
			a.draftDirty = true
		}
	})
}

func (a *App) headerEditor(c *ui.Context, t *ui.Theme) {
	ui.Column(c).Gap(6).Children(func() {
		ui.Text(c, "请求头").FontSize(12).TextColor(t.TextMuted)
		for i := range a.draft.Headers {
			index := i
			header := &a.draft.Headers[index]
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				name := ui.TextInput(c, &header.Name).Label(fmt.Sprintf("请求头 %d 名称", index+1)).Width(190)
				if name.Changed() {
					a.draftDirty = true
				}
				value := ui.TextInput(c, &header.Value).Label(fmt.Sprintf("请求头 %d 值", index+1)).Grow(1).
					Disabled(header.Credential != "")
				if value.Changed() {
					a.draftDirty = true
				}
				credential := ui.TextInput(c, &header.Credential).Label(fmt.Sprintf("请求头 %d 凭据", index+1)).Width(170)
				if credential.Changed() {
					a.draftDirty = true
					if header.Credential != "" {
						header.Value = ""
					}
				}
				ui.Button(c, "✕").Label(fmt.Sprintf("删除请求头 %d", index+1)).Padding(2, 8).OnClick(func() {
					a.draft.Headers = append(a.draft.Headers[:index], a.draft.Headers[index+1:]...)
					a.draftDirty = true
				})
			})
			if header.Credential == "" && header.Value != "" && localSensitiveHeader(header.Name) {
				ui.Text(c, fmt.Sprintf("请求头 %d 的值属于敏感字段，请填写凭据名", index+1)).
					FontSize(11).TextColor(t.Danger)
			}
		}
		if ui.Button(c, "添加请求头").Clicked() {
			a.draft.Headers = append(a.draft.Headers, workbench.Header{})
			a.draftDirty = true
		}
	})
}

func (a *App) debugBody(c *ui.Context, t *ui.Theme) {
	ui.Column(c).Gap(6).Children(func() {
		ui.Text(c, "请求体").FontSize(12).TextColor(t.TextMuted)
		body := ui.TextArea(c, &a.draft.Body).Label("请求体").Height(100)
		if body.Changed() {
			a.draftDirty = true
		}
	})
}

func (a *App) debugResponse(c *ui.Context, t *ui.Theme) {
	ui.Column(c).Gap(8).Children(func() {
		ui.Text(c, "响应").Bold()
		if a.debugResult == nil {
			ui.Text(c, "尚未发送").FontSize(12).TextColor(t.TextMuted)
			return
		}
		result := a.debugResult
		status := result.StatusText
		if status == "" && result.StatusCode > 0 {
			status = strconv.Itoa(result.StatusCode)
		}
		ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
			color := t.Success
			if result.Error != "" || result.StatusCode >= 400 {
				color = t.Danger
			} else if result.StatusCode >= 300 {
				color = t.Warning
			}
			ui.Textf(c, "%s · %d ms", status, result.Duration.Milliseconds()).Bold().TextColor(color)
			if result.Target != "" {
				ui.Text(c, result.Target).FontSize(12).TextColor(t.TextMuted)
			}
			if result.BodyTruncated {
				ui.Text(c, "报文已截断").FontSize(12).TextColor(t.Warning)
			}
		})
		if result.Error != "" {
			ui.Text(c, "错误："+result.Error).TextColor(t.Danger)
		}
		if len(result.Headers) > 0 {
			lines := make([]string, 0, len(result.Headers))
			for _, header := range result.Headers {
				lines = append(lines, header.Name+": "+header.Value)
			}
			ui.Text(c, strings.Join(lines, "\n")).FontSize(12).TextColor(t.TextMuted)
		}
		if result.Presentation.Kind == workbench.BodyBinary {
			ui.Text(c, result.Presentation.Note).TextColor(t.Warning)
			return
		}
		body := result.Presentation.FormattedJSON
		if body == "" {
			body = result.Presentation.Text
		}
		if body == "" {
			ui.Text(c, "响应体为空").FontSize(12).TextColor(t.TextMuted)
			return
		}
		ui.TextArea(c, &body).Label("响应正文").Height(200).ReadOnly(true)
		if result.Presentation.Note != "" {
			ui.Text(c, result.Presentation.Note).FontSize(11).TextColor(t.Warning)
		}
	})
}

func (a *App) sendDebug() {
	if a.debugSending {
		a.setStatus("正在发送，请稍候", statusNeutral)
		return
	}
	resolved, err := workbench.ResolveRequest(context.Background(), a.draft, a.selectedEnvironment(), a.opts.Credentials)
	if err != nil {
		a.setStatus("无法发送："+err.Error(), statusError)
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	generation := a.debugGen.Add(1)
	a.mu.Lock()
	a.debugCancel = cancel
	a.mu.Unlock()
	a.debugSending = true
	a.debugResult = nil
	a.setStatus("发送中…", statusNeutral)
	executor := a.executor
	a.startJob(func() {
		result := executor.Debug(ctx, resolved)
		a.post(func() {
			if a.debugGen.Load() != generation {
				return
			}
			cancel()
			a.mu.Lock()
			a.debugCancel = nil
			a.mu.Unlock()
			a.debugSending = false
			a.debugResult = &result
			if result.Error != "" {
				a.setStatus("发送失败："+result.Error, statusError)
			} else if result.StatusText != "" {
				a.setStatus("完成："+result.StatusText, statusSuccess)
			} else {
				a.setStatus(fmt.Sprintf("完成：HTTP %d", result.StatusCode), statusSuccess)
			}
			if historyErr := a.appendDebugHistory(result); historyErr != nil {
				a.setStatus(a.status+"；历史未保存："+historyErr.Error(), statusError)
			}
			if a.historyKind == history.KindDebug {
				a.refreshHistory()
			}
		})
	})
}

func (a *App) environmentEditor(c *ui.Context, t *ui.Theme) {
	ui.Column(c).Gap(8).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "环境").Bold()
			ui.Textf(c, "%d 个环境", len(a.workspace.Environments)).FontSize(12).TextColor(t.TextMuted)
			if ui.Button(c, "添加环境").Clicked() {
				a.workspace.Environments = append(a.workspace.Environments, workbench.Environment{
					ID:   workbench.NewID(),
					Name: "新环境",
				})
				a.dirty = true
			}
		})
		for i := range a.workspace.Environments {
			index := i
			env := &a.workspace.Environments[index]
			ui.Column(c).Gap(4).Children(func() {
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					name := ui.TextInput(c, &env.Name).Label(fmt.Sprintf("环境 %d 名称", index+1)).Width(190)
					if name.Changed() {
						a.dirty = true
					}
					base := ui.TextInput(c, &env.BaseURL).Label(fmt.Sprintf("环境 %d 基础地址", index+1)).Grow(1)
					if base.Changed() {
						a.dirty = true
					}
					ui.Button(c, "✕").Label(fmt.Sprintf("删除环境 %d", index+1)).Padding(2, 8).OnClick(func() {
						a.workspace.Environments = append(a.workspace.Environments[:index], a.workspace.Environments[index+1:]...)
						delete(a.envVarText, env.ID)
						if a.debugEnvID == env.ID {
							a.debugEnvID = ""
						}
						a.dirty = true
					})
				})
				text, ok := a.envVarText[env.ID]
				if !ok {
					text = formatVariables(env.Variables)
					a.envVarText[env.ID] = text
				}
				variables := ui.TextArea(c, &text).Label(fmt.Sprintf("环境 %d 变量", index+1)).Height(60)
				if variables.Changed() {
					a.envVarText[env.ID] = text
					env.Variables = parseVariables(text)
					a.dirty = true
				}
				ui.Text(c, "变量每行一个，格式 name=value").FontSize(11).TextColor(t.TextMuted)
			})
		}
	})
}

func (a *App) credentialEditor(c *ui.Context, t *ui.Theme) {
	ui.Column(c).Gap(6).Children(func() {
		ui.Text(c, "本机凭据").Bold()
		ui.Text(c, "敏感请求头填写凭据名；凭据值只保存到本机凭据后端，不写入工作区或历史").
			FontSize(11).TextColor(t.TextMuted)
		if a.opts.Credentials == nil {
			ui.Text(c, "凭据后端不可用").FontSize(12).TextColor(t.Danger)
			return
		}
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.TextInput(c, &a.credentialName).Label("凭据名称").Width(220)
			ui.TextInput(c, &a.credentialValue).Label("凭据值").Password().Width(260)
			if ui.Button(c, "保存凭据").Clicked() {
				if err := a.opts.Credentials.Set(a.credentialName, a.credentialValue); err != nil {
					a.setStatus("保存凭据失败："+err.Error(), statusError)
				} else {
					a.credentialValue = ""
					a.setStatus("凭据已保存到本机", statusSuccess)
				}
			}
			if ui.Button(c, "删除凭据").Clicked() {
				if err := a.opts.Credentials.Delete(a.credentialName); err != nil {
					a.setStatus("删除凭据失败："+err.Error(), statusError)
				} else {
					a.setStatus("凭据已删除", statusNeutral)
				}
			}
		})
	})
}

func (a *App) diagnosticsView(c *ui.Context, t *ui.Theme) {
	if len(a.opened.Diagnostics) == 0 {
		return
	}
	ui.Column(c).Gap(4).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Textf(c, "迁移提示 %d 条", len(a.opened.Diagnostics)).Bold().TextColor(t.Warning)
			if ui.Button(c, "关闭迁移提示").Clicked() {
				a.opened.Diagnostics = nil
			}
		})
		for _, diagnostic := range a.opened.Diagnostics {
			ui.Textf(c, "%s：%s", diagnostic.Path, diagnostic.Message).FontSize(11).TextColor(t.TextMuted)
		}
	})
}

func localSensitiveHeader(name string) bool {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "authorization", "proxy-authorization", "cookie", "set-cookie", "x-api-key", "token":
		return true
	}
	return false
}

func formatVariables(variables map[string]string) string {
	if len(variables) == 0 {
		return ""
	}
	keys := make([]string, 0, len(variables))
	for key := range variables {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	lines := make([]string, 0, len(keys))
	for _, key := range keys {
		lines = append(lines, key+"="+variables[key])
	}
	return strings.Join(lines, "\n")
}

func parseVariables(text string) map[string]string {
	variables := make(map[string]string)
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		key, value, found := strings.Cut(line, "=")
		key = strings.TrimSpace(key)
		if !found || key == "" {
			continue
		}
		variables[key] = strings.TrimSpace(value)
	}
	return variables
}
