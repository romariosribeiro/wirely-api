package server

import (
	"encoding/json"
	"net/http"
	"sync"

	"github.com/romariosribeiro/wirely-api/internal/buildinfo"
)

var extendedOpenAPI struct {
	sync.Once
	data []byte
}

func openAPI(w http.ResponseWriter, _ *http.Request) {
	extendedOpenAPI.Do(func() { extendedOpenAPI.data = buildExtendedOpenAPI() })
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=300")
	_, _ = w.Write(extendedOpenAPI.data)
}

func buildExtendedOpenAPI() []byte {
	var spec map[string]any
	if json.Unmarshal([]byte(openAPISpec), &spec) != nil {
		return []byte(openAPISpec)
	}
	spec["info"].(map[string]any)["version"] = buildinfo.Version
	paths := spec["paths"].(map[string]any)
	spec["tags"] = append(spec["tags"].([]any), map[string]any{"name": "Status"}, map[string]any{"name": "Alertas"})
	schemas := spec["components"].(map[string]any)["schemas"].(map[string]any)
	var additions map[string]any
	_ = json.Unmarshal([]byte(openAPIAdditionSchemas), &additions)
	for name, schema := range additions {
		schemas[name] = schema
	}
	spec["webhooks"] = map[string]any{"call.log": map[string]any{"post": map[string]any{
		"summary":     "Registro de chamada sincronizado pelo WhatsApp",
		"description": "Ative CALL no webhook da instância. Use instanceId e data.id para relacionar o registro aos demais eventos da mesma chamada.",
		"requestBody": jsonBody("CallLogEvent"),
		"responses":   map[string]any{"2XX": map[string]any{"description": "Evento recebido"}},
	}}}
	paths["/api/messages/{messageID}/thumbnail"] = downloadAttachmentOperation(
		"Mensagens", "Baixar miniatura da mensagem", "downloadMessageThumbnail",
		"Baixa uma miniatura recebida com a mensagem. Miniaturas de Status recebidos expiram 24 horas após o armazenamento. O ID e a URL são enviados em data.id e data.thumbnail.downloadUrl no evento de mensagem. Retorna 404 quando não há miniatura armazenada.",
		[]string{"image/jpeg", "image/webp", "image/png"}, "MessageID",
	)
	paths["/api/groups/{groupJID}/history/{messageID}"] = downloadAttachmentOperation(
		"Grupos", "Baixar pacote de histórico do grupo", "downloadGroupHistoryBundle",
		"Baixa um pacote de mensagens recentes compartilhado pelo WhatsApp ao entrar no grupo. No evento history.sync com data.type GROUP_HISTORY_BUNDLE e data.available true, use data.groupJid, data.messageId ou a URL em data.downloadUrl. O pacote contém o protobuf GroupHistory comprimido com zlib e não é importado para o histórico local.",
		[]string{"application/octet-stream"}, "GroupJID", "HistoryBundleMessageID",
	)
	parameters := spec["components"].(map[string]any)["parameters"].(map[string]any)
	parameters["HistoryBundleMessageID"] = map[string]any{
		"name": "messageID", "in": "path", "required": true,
		"description": "ID do pacote informado em data.messageId do evento history.sync.",
		"schema":      map[string]any{"type": "string", "minLength": 1},
	}

	addJSONPath(paths, "/api/send/location/live", "post", "Mensagens", "Enviar localização ao vivo (experimental)", "LiveLocationRequest", 201)
	addJSONPath(paths, "/api/messages/forward", "post", "Mensagens", "Encaminhar mensagem do histórico local", "ForwardMessageRequest", 201)
	addJSONPath(paths, "/api/chats/disappearing", "put", "Conversas", "Configurar mensagens temporárias", "DisappearingRequest", 200)
	paths["/api/presence"] = map[string]any{"post": bearerOperation("Conversas", "Definir presença global da instância", 200, "PresenceState", jsonBody("SetPresenceRequest"))}
	paths["/api/presence/subscribe"] = map[string]any{"post": bearerOperation("Conversas", "Assinar presença de um contato", 200, "PresenceState", jsonBody("PresencePhoneRequest"))}
	getPresence := bearerOperation("Conversas", "Consultar última presença recebida", 200, "PresenceState", nil)
	getPresence["parameters"] = []any{map[string]any{"name": "phone", "in": "path", "required": true, "schema": map[string]any{"type": "string"}}}
	paths["/api/presence/{phone}"] = map[string]any{"get": getPresence}
	paths["/api/events"] = map[string]any{"get": map[string]any{"tags": []string{"Atividade"}, "summary": "Receber eventos em tempo real por SSE", "security": []any{map[string]any{"BearerAuth": []any{}}}, "parameters": []any{map[string]any{"name": "events", "in": "query", "schema": map[string]any{"type": "string"}, "description": "Eventos separados por vírgula. Inclua pairing.updated explicitamente para receber data.status, data.expiresIn e, quando disponível, data.code."}}, "responses": map[string]any{"200": map[string]any{"description": "Fluxo Server-Sent Events", "content": map[string]any{"text/event-stream": map[string]any{"schema": map[string]any{"type": "string"}}}}}}}
	addJSONPath(paths, "/api/status/text", "post", "Status", "Publicar Status de texto", "StatusTextRequest", 201)
	paths["/api/alert-integrations"] = map[string]any{
		"get": cookieOperation("Consultar integrações de alertas", 200, "AlertIntegrations", nil),
		"put": cookieOperation("Salvar integrações Telegram e SMTP", 200, "AlertIntegrations", jsonBody("AlertIntegrationsUpdate")),
	}
	paths["/api/alert-integrations/test/telegram"] = map[string]any{"post": cookieOperation("Enviar alerta de teste pelo Telegram", 200, "AlertTestResult", nil)}
	paths["/api/alert-integrations/test/smtp"] = map[string]any{"post": cookieOperation("Enviar alerta de teste por SMTP", 200, "AlertTestResult", nil)}
	paths["/api/status/media"] = map[string]any{"post": bearerOperation("Status", "Publicar Status com imagem ou vídeo", 201, "SentMessage", map[string]any{"required": true, "content": map[string]any{"multipart/form-data": map[string]any{"schema": map[string]any{"$ref": "#/components/schemas/StatusMediaRequest"}}}})}
	addJSONPath(paths, "/api/groups/{groupJID}/description", "patch", "Grupos", "Alterar descrição do grupo", "GroupDescriptionRequest", 204)
	paths["/api/groups/{groupJID}/photo"] = map[string]any{
		"put":    bearerOperation("Grupos", "Definir foto do grupo", 200, "PictureResult", map[string]any{"required": true, "content": map[string]any{"multipart/form-data": map[string]any{"schema": map[string]any{"$ref": "#/components/schemas/PhotoUpload"}}}}),
		"delete": bearerOperation("Grupos", "Remover foto do grupo", 204, "", nil),
	}
	paths["/api/groups/{groupJID}/leave"] = map[string]any{"post": bearerOperation("Grupos", "Sair do grupo", 204, "", nil)}
	addJSONPath(paths, "/api/groups/{groupJID}/permissions", "patch", "Grupos", "Controlar envio e edição de informações", "GroupPermissionsRequest", 204)
	addJSONPath(paths, "/api/groups/{groupJID}/join-approval", "put", "Grupos", "Ativar aprovação de novos membros", "GroupJoinApprovalRequest", 204)
	paths["/api/groups/{groupJID}/join-requests"] = map[string]any{
		"get":  bearerOperation("Grupos", "Listar solicitações de entrada", 200, "GroupJoinRequestList", nil),
		"post": bearerOperation("Grupos", "Aprovar ou rejeitar solicitações", 200, "GroupParticipantList", jsonBody("GroupJoinRequestAction")),
	}
	for _, path := range []string{
		"/api/groups/{groupJID}/description",
		"/api/groups/{groupJID}/photo",
		"/api/groups/{groupJID}/leave",
		"/api/groups/{groupJID}/permissions",
		"/api/groups/{groupJID}/join-approval",
		"/api/groups/{groupJID}/join-requests",
	} {
		for _, operation := range paths[path].(map[string]any) {
			operation.(map[string]any)["parameters"] = []any{map[string]any{
				"name": "groupJID", "in": "path", "required": true,
				"description": "JID completo do grupo retornado por GET /api/groups.",
				"schema":      map[string]any{"type": "string", "pattern": "@g\\.us$"},
			}}
		}
	}

	addAdvancedMessageProperties(schemas, "TextRequest", true)
	addAdvancedMessageProperties(schemas, "LocationRequest", false)
	addAdvancedMessageProperties(schemas, "ContactRequest", false)
	requestBodies := spec["components"].(map[string]any)["requestBodies"].(map[string]any)
	media := requestBodies["Media"].(map[string]any)
	mediaProps := media["content"].(map[string]any)["multipart/form-data"].(map[string]any)["schema"].(map[string]any)["properties"].(map[string]any)
	mediaProps["messageOptions"] = map[string]any{"type": "string", "description": "JSON com replyTo, mentions e forwarded"}
	mediaProps["viewOnce"] = map[string]any{"type": "boolean", "description": "Somente imagem ou vídeo"}
	queueMedia := requestBodies["QueueMedia"].(map[string]any)
	queueMediaProps := queueMedia["content"].(map[string]any)["multipart/form-data"].(map[string]any)["schema"].(map[string]any)["properties"].(map[string]any)
	duration := map[string]any{"type": "integer", "minimum": 1, "maximum": 4294967295, "example": 30, "description": "Somente áudio. Duração em segundos inteiros. Para OGG/Opus, a duração é detectada quando possível se o campo estiver ausente."}
	mediaProps["duration"] = duration
	queueMediaProps["duration"] = duration
	schemas["JobPayload"].(map[string]any)["properties"].(map[string]any)["duration"] = duration
	addSendErrorDocumentation(paths, schemas)

	data, err := json.MarshalIndent(spec, "", "  ")
	if err != nil {
		return []byte(openAPISpec)
	}
	return data
}

func downloadAttachmentOperation(tag, summary, operationID, description string, contentTypes []string, parameterRefs ...string) map[string]any {
	parameters := make([]any, 0, len(parameterRefs)+1)
	for _, ref := range parameterRefs {
		parameters = append(parameters, map[string]any{"$ref": "#/components/parameters/" + ref})
	}
	parameters = append(parameters, map[string]any{
		"name": "format", "in": "query", "description": "file retorna os bytes. base64 retorna JSON com o conteúdo no campo data.",
		"schema": map[string]any{"type": "string", "enum": []string{"file", "base64"}, "default": "file"},
	})
	content := map[string]any{
		"application/json": map[string]any{"schema": map[string]any{"$ref": "#/components/schemas/ReceivedMediaBase64"}},
	}
	for _, contentType := range contentTypes {
		content[contentType] = map[string]any{"schema": map[string]any{"type": "string", "format": "binary"}}
	}
	return map[string]any{"get": map[string]any{
		"tags": []string{tag}, "summary": summary, "description": description, "operationId": operationID,
		"security": []any{map[string]any{"BearerAuth": []any{}}}, "parameters": parameters,
		"responses": map[string]any{
			"200": map[string]any{"description": "Arquivo ou JSON com o conteúdo em Base64", "content": content},
			"401": map[string]any{"$ref": "#/components/responses/Unauthorized"},
			"404": map[string]any{"$ref": "#/components/responses/NotFound"},
			"422": map[string]any{"$ref": "#/components/responses/InvalidPayload"},
			"500": map[string]any{"description": "Falha ao abrir o arquivo armazenado"},
			"503": map[string]any{"description": "Armazenamento indisponível"},
		},
	}}
}

func addSendErrorDocumentation(paths, schemas map[string]any) {
	properties := schemas["Error"].(map[string]any)["properties"].(map[string]any)
	properties["code"] = map[string]any{"type": "string", "description": "Código opcional para tratamento automático. recipient_not_on_whatsapp indica destinatário sem WhatsApp.", "example": "recipient_not_on_whatsapp"}
	properties["retryable"] = map[string]any{"type": "boolean", "description": "Quando false, não repita automaticamente o envio sem corrigir o destinatário."}
	for _, path := range []string{"/api/send/text", "/api/send/media", "/api/send/location", "/api/send/location/live", "/api/send/contact", "/api/send/poll", "/api/send/reaction", "/api/messages/forward", "/api/instances/{id}/chats/{chat}/messages"} {
		operation := paths[path].(map[string]any)["post"].(map[string]any)
		operation["responses"].(map[string]any)["422"] = map[string]any{
			"description": "Conteúdo inválido ou destinatário sem WhatsApp. Consulte code; erros temporários de consulta não são tratados como número inexistente.",
			"content": map[string]any{"application/json": map[string]any{
				"schema": map[string]any{"$ref": "#/components/schemas/Error"},
				"examples": map[string]any{"recipientNotOnWhatsApp": map[string]any{
					"summary": "Destinatário sem WhatsApp",
					"value":   map[string]any{"error": "recipient is not on WhatsApp; check the phone number and country code before sending again", "code": "recipient_not_on_whatsapp", "retryable": false},
				}},
			}},
		}
	}
}

func addAdvancedMessageProperties(schemas map[string]any, name string, linkPreview bool) {
	properties := schemas[name].(map[string]any)["properties"].(map[string]any)
	properties["replyTo"] = map[string]any{"$ref": "#/components/schemas/ReplyOptions", "description": "Mensagem que será respondida."}
	properties["mentions"] = map[string]any{"type": "array", "maxItems": 100, "description": "Telefones ou JIDs mencionados na mensagem.", "items": map[string]any{"type": "string"}}
	properties["forwarded"] = map[string]any{"type": "boolean", "description": "Exibe a indicação de mensagem encaminhada."}
	if linkPreview {
		properties["linkPreview"] = map[string]any{"type": "boolean", "description": "Gera automaticamente a prévia do primeiro link."}
		properties["button"] = map[string]any{
			"type": "object", "required": []string{"label", "url"}, "additionalProperties": false,
			"description": "Botão nativo com link (experimental). Use sem linkPreview.",
			"properties": map[string]any{
				"label": map[string]any{"type": "string", "minLength": 1, "maxLength": 20, "example": "Abrir pedido"},
				"url":   map[string]any{"type": "string", "format": "uri", "maxLength": 2048, "description": "URL HTTP ou HTTPS sem credenciais.", "example": "https://example.org/pedido/123"},
			},
		}
	}
}

func addJSONPath(paths map[string]any, path, method, tag, summary, requestSchema string, status int) {
	paths[path] = map[string]any{method: bearerOperation(tag, summary, status, responseSchema(status), jsonBody(requestSchema))}
}

func responseSchema(status int) string {
	if status == 201 {
		return "SentMessage"
	}
	if status == 204 {
		return ""
	}
	return "ChatActionResult"
}
func jsonBody(schema string) map[string]any {
	return map[string]any{"required": true, "content": map[string]any{"application/json": map[string]any{"schema": map[string]any{"$ref": "#/components/schemas/" + schema}}}}
}
func bearerOperation(tag, summary string, status int, schema string, body map[string]any) map[string]any {
	response := map[string]any{"description": "Operação concluída"}
	if schema != "" {
		response["content"] = map[string]any{"application/json": map[string]any{"schema": map[string]any{"$ref": "#/components/schemas/" + schema}}}
	}
	operation := map[string]any{"tags": []string{tag}, "summary": summary, "security": []any{map[string]any{"BearerAuth": []any{}}}, "responses": map[string]any{string(rune('0'+status/100)) + string(rune('0'+status/10%10)) + string(rune('0'+status%10)): response}}
	if body != nil {
		operation["requestBody"] = body
	}
	return operation
}

func cookieOperation(summary string, status int, schema string, body map[string]any) map[string]any {
	operation := bearerOperation("Alertas", summary, status, schema, body)
	operation["security"] = []any{map[string]any{"CookieAuth": []any{}}}
	return operation
}

const openAPIAdditionSchemas = `{
  "CallLogEvent":{"type":"object","required":["id","event","instanceId","timestamp","data"],"properties":{
    "id":{"type":"string","description":"Identificador do evento."},"event":{"const":"call.log"},"instanceId":{"type":"string"},"timestamp":{"type":"string","format":"date-time","description":"Horário da atualização do registro."},
    "data":{"type":"object","required":["id","source","media","durationSeconds"],"properties":{
      "id":{"type":"string","description":"ID da chamada, compartilhado com call.accept e demais eventos da mesma ligação."},"source":{"const":"app_state"},
      "media":{"enum":["audio","video",null],"description":"Tipo informado pelo WhatsApp ou null."},"durationSeconds":{"type":["integer","null"],"minimum":0,"description":"Duração em segundos informada pelo WhatsApp ou null."},
      "result":{"type":"string","example":"CONNECTED"},"incoming":{"type":"boolean"},"creator":{"type":"string"},"group":{"type":"string"},"startedAt":{"type":"string","format":"date-time"}
    }}
  }},
  "ReplyOptions":{"type":"object","required":["messageId"],"properties":{"messageId":{"type":"string","description":"ID da mensagem respondida."},"participant":{"type":"string","description":"Autor da mensagem; necessário ao responder mensagens recebidas em grupo."},"text":{"type":"string","description":"Texto citado opcional quando disponível."}}},
  "LiveLocationRequest":{"type":"object","required":["recipient","latitude","longitude"],"properties":{"recipient":{"type":"string"},"latitude":{"type":"number","minimum":-90,"maximum":90},"longitude":{"type":"number","minimum":-180,"maximum":180},"accuracy":{"type":"integer"},"speed":{"type":"number"},"bearing":{"type":"integer","maximum":359},"caption":{"type":"string"},"sequence":{"type":"integer"},"timeOffset":{"type":"integer"}}},
  "ForwardMessageRequest":{"type":"object","required":["chat","messageId","recipient"],"properties":{"chat":{"type":"string"},"messageId":{"type":"string"},"recipient":{"type":"string"}}},
  "DisappearingRequest":{"type":"object","required":["chat","duration"],"properties":{"chat":{"type":"string"},"duration":{"type":"string","enum":["off","24h","7d","90d"]}}},
  "SetPresenceRequest":{"type":"object","required":["presence"],"properties":{"presence":{"type":"string","enum":["available","unavailable"]}}},
  "PresencePhoneRequest":{"type":"object","required":["phone"],"properties":{"phone":{"type":"string"}}},
  "PresenceState":{"type":"object","required":["presence"],"properties":{"phone":{"type":"string"},"jid":{"type":"string"},"presence":{"type":"string","enum":["available","unavailable","unknown"]},"lastSeen":{"type":"string","format":"date-time"},"updatedAt":{"type":"string","format":"date-time"}}},
  "StatusTextRequest":{"type":"object","required":["text"],"properties":{"text":{"type":"string","maxLength":700},"background":{"type":"integer"},"textColor":{"type":"integer"},"font":{"type":"integer","minimum":0,"maximum":10}}},
  "StatusMediaRequest":{"type":"object","required":["type","file"],"properties":{"type":{"type":"string","enum":["image","video"]},"file":{"type":"string","format":"binary"},"caption":{"type":"string"}}},
  "GroupDescriptionRequest":{"type":"object","required":["description"],"properties":{"description":{"type":"string","maxLength":2048}}},
  "PhotoUpload":{"type":"object","required":["file"],"properties":{"file":{"type":"string","format":"binary"}}},
  "PictureResult":{"type":"object","properties":{"pictureId":{"type":"string"}}},
  "GroupPermissionsRequest":{"type":"object","properties":{"announce":{"type":"boolean","description":"Somente administradores enviam"},"locked":{"type":"boolean","description":"Somente administradores editam informações"}}},
  "GroupJoinApprovalRequest":{"type":"object","required":["enabled"],"properties":{"enabled":{"type":"boolean"}}},
  "GroupJoinRequestAction":{"type":"object","required":["action","participants"],"properties":{"action":{"type":"string","enum":["approve","reject"]},"participants":{"type":"array","items":{"type":"string"}}}},
  "GroupJoinRequestList":{"type":"object","properties":{"data":{"type":"array","items":{"type":"object","properties":{"jid":{"type":"string"},"phone":{"type":"string"},"requestedAt":{"type":"string","format":"date-time"}}}}}},
  "GroupParticipantList":{"type":"object","properties":{"data":{"type":"array","items":{"$ref":"#/components/schemas/GroupParticipant"}}}},
  "TelegramAlertConfig":{"type":"object","properties":{"enabled":{"type":"boolean"},"hasToken":{"type":"boolean","readOnly":true},"chatId":{"type":"string"},"instanceIds":{"type":"array","items":{"type":"string"}}}},
  "SMTPAlertConfig":{"type":"object","properties":{"enabled":{"type":"boolean"},"host":{"type":"string"},"port":{"type":"integer","minimum":1,"maximum":65535},"security":{"type":"string","enum":["starttls","tls","none"]},"username":{"type":"string"},"hasPassword":{"type":"boolean","readOnly":true},"from":{"type":"string"},"recipient":{"type":"string"},"instanceIds":{"type":"array","items":{"type":"string"}}}},
  "AlertIntegrations":{"type":"object","properties":{"telegram":{"$ref":"#/components/schemas/TelegramAlertConfig"},"smtp":{"$ref":"#/components/schemas/SMTPAlertConfig"}}},
  "AlertIntegrationsUpdate":{"type":"object","properties":{"telegram":{"allOf":[{"$ref":"#/components/schemas/TelegramAlertConfig"}],"properties":{"token":{"type":"string","writeOnly":true},"clearToken":{"type":"boolean"}}},"smtp":{"allOf":[{"$ref":"#/components/schemas/SMTPAlertConfig"}],"properties":{"password":{"type":"string","writeOnly":true},"clearPassword":{"type":"boolean"}}}}},
  "AlertTestResult":{"type":"object","properties":{"status":{"type":"string","enum":["sent"]}}}
}`
