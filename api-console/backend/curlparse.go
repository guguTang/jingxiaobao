package main

import (
	"encoding/base64"
	"fmt"
	"net/url"
	"strings"
	"unicode"
)

type parsedCurl struct {
	Method  string
	URL     string
	Headers []HeaderKV
	Body    *string
}

func parseCurl(input string) (*parsedCurl, error) {
	tokens, err := splitCurl(input)
	if err != nil {
		return nil, err
	}
	if len(tokens) == 0 {
		return nil, fmt.Errorf("请粘贴 curl 命令")
	}
	if strings.EqualFold(tokens[0], "curl") || strings.HasSuffix(strings.ToLower(tokens[0]), "/curl") {
		tokens = tokens[1:]
	}
	if len(tokens) == 0 {
		return nil, fmt.Errorf("curl 命令里没有地址")
	}

	method := ""
	rawURL := ""
	headers := []HeaderKV{}
	dataParts := []string{}
	getMode := false
	headMode := false
	jsonMode := false

	needValue := func(i *int, opt string) (string, error) {
		if *i+1 >= len(tokens) {
			return "", fmt.Errorf("%s 后面缺少内容", opt)
		}
		*i++
		return tokens[*i], nil
	}

	for i := 0; i < len(tokens); i++ {
		tok := tokens[i]
		if tok == "--" {
			continue
		}
		if !strings.HasPrefix(tok, "-") || tok == "-" {
			if rawURL == "" {
				rawURL = tok
			}
			continue
		}

		opt := tok
		inline := ""
		hasInline := false
		if strings.HasPrefix(tok, "--") {
			if eq := strings.Index(tok, "="); eq >= 0 {
				opt = tok[:eq]
				inline = tok[eq+1:]
				hasInline = true
			}
		} else if len(tok) > 2 && !strings.HasPrefix(tok, "--") {
			// -XPOST, -HName: value is unusual; only split known short options with attached value
			short := tok[:2]
			switch short {
			case "-X", "-H", "-d", "-b", "-A", "-e", "-u":
				opt = short
				inline = tok[2:]
				hasInline = true
			}
		}

		value := func() (string, error) {
			if hasInline {
				return inline, nil
			}
			return needValue(&i, opt)
		}

		switch opt {
		case "-X", "--request":
			v, err := value()
			if err != nil {
				return nil, err
			}
			method = strings.ToUpper(strings.TrimSpace(v))
		case "-H", "--header":
			v, err := value()
			if err != nil {
				return nil, err
			}
			name, val, ok := strings.Cut(v, ":")
			if !ok || strings.TrimSpace(name) == "" {
				return nil, fmt.Errorf("请求头格式不对：%s", v)
			}
			headers = append(headers, HeaderKV{Name: strings.TrimSpace(name), Value: strings.TrimSpace(val)})
		case "-d", "--data", "--data-raw", "--data-binary", "--data-ascii", "--data-urlencode":
			v, err := value()
			if err != nil {
				return nil, err
			}
			if strings.HasPrefix(v, "@") {
				return nil, fmt.Errorf("不支持从文件读取请求体")
			}
			dataParts = append(dataParts, v)
		case "--json":
			v, err := value()
			if err != nil {
				return nil, err
			}
			jsonMode = true
			dataParts = append(dataParts, v)
		case "-G", "--get":
			getMode = true
		case "-I", "--head":
			headMode = true
		case "-b", "--cookie":
			v, err := value()
			if err != nil {
				return nil, err
			}
			headers = append(headers, HeaderKV{Name: "Cookie", Value: v})
		case "-A", "--user-agent":
			v, err := value()
			if err != nil {
				return nil, err
			}
			headers = append(headers, HeaderKV{Name: "User-Agent", Value: v})
		case "-e", "--referer":
			v, err := value()
			if err != nil {
				return nil, err
			}
			headers = append(headers, HeaderKV{Name: "Referer", Value: v})
		case "-u", "--user":
			v, err := value()
			if err != nil {
				return nil, err
			}
			headers = append(headers, HeaderKV{Name: "Authorization", Value: "Basic " + base64.StdEncoding.EncodeToString([]byte(v))})
		case "--url":
			v, err := value()
			if err != nil {
				return nil, err
			}
			rawURL = v
		case "--compressed", "-k", "--insecure", "-s", "--silent", "-S", "--show-error", "-L", "--location",
			"-v", "--verbose", "-i", "--include", "-f", "--fail", "-g", "--globoff", "--http1.1", "--http2",
			"-N", "--no-buffer", "--path-as-is", "-#", "--progress-bar", "-n", "--netrc":
			// flags that do not change the saved request
		case "-o", "--output", "-x", "--proxy", "--connect-timeout", "-m", "--max-time", "-w", "--write-out",
			"--retry", "-c", "--cookie-jar", "-E", "--cert", "--cacert":
			if !hasInline {
				if _, err := needValue(&i, opt); err != nil {
					return nil, err
				}
			}
		default:
			if strings.HasPrefix(opt, "-") {
				// ignore unknown flags without consuming the next token unless it looks like a value? 
				// Unknown flags with values could swallow URL. Leave next token.
				continue
			}
		}
	}

	if rawURL == "" {
		return nil, fmt.Errorf("curl 命令里没有地址")
	}
	if !strings.Contains(rawURL, "://") {
		rawURL = "https://" + rawURL
	}
	parsed, err := url.Parse(rawURL)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return nil, fmt.Errorf("地址无效")
	}

	bodyText := strings.Join(dataParts, "&")
	if getMode && bodyText != "" {
		if parsed.RawQuery == "" {
			parsed.RawQuery = bodyText
		} else {
			parsed.RawQuery += "&" + bodyText
		}
		bodyText = ""
	}
	if method == "" {
		switch {
		case headMode:
			method = "HEAD"
		case len(dataParts) > 0 && !getMode:
			method = "POST"
		default:
			method = "GET"
		}
	}
	switch method {
	case "GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS":
	default:
		return nil, fmt.Errorf("不支持的方法 %s", method)
	}
	if jsonMode {
		if !hasHeader(headers, "content-type") {
			headers = append(headers, HeaderKV{Name: "Content-Type", Value: "application/json"})
		}
		if !hasHeader(headers, "accept") {
			headers = append(headers, HeaderKV{Name: "Accept", Value: "application/json"})
		}
	}
	var body *string
	if bodyText != "" {
		body = &bodyText
	}
	return &parsedCurl{Method: method, URL: parsed.String(), Headers: headers, Body: body}, nil
}

func hasHeader(headers []HeaderKV, name string) bool {
	for _, h := range headers {
		if strings.EqualFold(h.Name, name) {
			return true
		}
	}
	return false
}

func splitCurl(input string) ([]string, error) {
	s := strings.ReplaceAll(input, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\\\n", " ")
	s = strings.ReplaceAll(s, "^\n", " ")
	var tokens []string
	var b strings.Builder
	inToken := false
	runes := []rune(s)
	flush := func() {
		if inToken {
			tokens = append(tokens, b.String())
			b.Reset()
			inToken = false
		}
	}
	for i := 0; i < len(runes); i++ {
		c := runes[i]
		switch {
		case c == '\'':
			inToken = true
			i++
			for i < len(runes) && runes[i] != '\'' {
				b.WriteRune(runes[i])
				i++
			}
			if i >= len(runes) {
				return nil, fmt.Errorf("curl 命令里的单引号没有闭合")
			}
		case c == '"':
			inToken = true
			i++
			for i < len(runes) && runes[i] != '"' {
				if runes[i] == '\\' && i+1 < len(runes) {
					i++
					b.WriteRune(runes[i])
					i++
					continue
				}
				b.WriteRune(runes[i])
				i++
			}
			if i >= len(runes) {
				return nil, fmt.Errorf("curl 命令里的双引号没有闭合")
			}
		case c == '$' && i+1 < len(runes) && runes[i+1] == '\'':
			inToken = true
			i += 2
			for i < len(runes) && runes[i] != '\'' {
				if runes[i] == '\\' && i+1 < len(runes) {
					i++
					switch runes[i] {
					case 'n':
						b.WriteByte('\n')
					case 't':
						b.WriteByte('\t')
					case 'r':
						b.WriteByte('\r')
					default:
						b.WriteRune(runes[i])
					}
					i++
					continue
				}
				b.WriteRune(runes[i])
				i++
			}
			if i >= len(runes) {
				return nil, fmt.Errorf("curl 命令里的引号没有闭合")
			}
		case c == '\\' && i+1 < len(runes):
			inToken = true
			i++
			b.WriteRune(runes[i])
		case unicode.IsSpace(c):
			flush()
		default:
			inToken = true
			b.WriteRune(c)
		}
	}
	flush()
	return tokens, nil
}
