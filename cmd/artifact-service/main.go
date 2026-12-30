// Package main 是成果服务的唯一组合根：装配窄端口后启动单一 HTTPS 监听。
package main

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"time"
)

// 具名常量：请求头超时与两种只校验不监听的检查模式。
const (
	readHeaderTimeout = 5 * time.Second
	checkConfigFlag   = "--check-config"
	checkAssemblyFlag = "--check-assembly"
)

// main 只做配置读取、检查模式分派、装配与监听；安全停机按后续能力组接入。
func main() {
	cfg := Load()
	if len(os.Args) > 1 {
		if err := runCheck(os.Args[1], cfg); err != nil {
			fmt.Fprintln(os.Stderr, "检查失败:", err)
			os.Exit(1)
		}
		return
	}
	handler, err := assemble(cfg)
	if err != nil {
		fmt.Fprintln(os.Stderr, "装配失败:", err)
		os.Exit(1)
	}
	server := &http.Server{
		Addr:              cfg.ListenAddress,
		Handler:           handler,
		ReadHeaderTimeout: readHeaderTimeout,
	}
	if err = server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		fmt.Fprintln(os.Stderr, "监听失败:", err)
		os.Exit(1)
	}
}

// runCheck 只做静态参数或正式安全装配校验，不监听、不迁移、不调用工具。
func runCheck(flag string, cfg Config) error {
	switch flag {
	case checkConfigFlag:
		return cfg.Validate()
	case checkAssemblyFlag:
		_, err := assemble(cfg)
		return err
	default:
		return errors.New("未知检查模式")
	}
}
