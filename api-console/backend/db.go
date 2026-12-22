package main

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// 持久化：默认 SQLite（data/jingxiaobao.db），可用环境变量切到 PostgreSQL。
//
// 切换 PostgreSQL：
//   export JXB_DB_DRIVER=postgres
//   export JXB_DB_DSN="host=127.0.0.1 user=jxb password=... dbname=jxb port=5432 sslmode=disable TimeZone=Asia/Shanghai"
//
// SQLite（默认）：
//   export JXB_DB_DRIVER=sqlite   # 可省略
//   export JXB_DB_PATH=data/jingxiaobao.db  # 相对 rootDir，可省略

var (
	appDB   *gorm.DB
	appDBMu sync.RWMutex
)

func db() *gorm.DB {
	appDBMu.RLock()
	defer appDBMu.RUnlock()
	return appDB
}

func initDB() error {
	driver := strings.ToLower(strings.TrimSpace(os.Getenv("JXB_DB_DRIVER")))
	if driver == "" {
		driver = "sqlite"
	}
	cfg := &gorm.Config{
		Logger: logger.New(log.New(os.Stdout, "", log.LstdFlags), logger.Config{
			SlowThreshold:             800 * time.Millisecond,
			LogLevel:                  logger.Warn,
			IgnoreRecordNotFoundError: true,
		}),
	}
	var (
		gdb *gorm.DB
		err error
	)
	switch driver {
	case "postgres", "postgresql", "pg":
		dsn := strings.TrimSpace(os.Getenv("JXB_DB_DSN"))
		if dsn == "" {
			return fmt.Errorf("JXB_DB_DRIVER=postgres 时需要设置 JXB_DB_DSN")
		}
		gdb, err = gorm.Open(postgres.Open(dsn), cfg)
	case "sqlite", "sqlite3":
		rel := strings.TrimSpace(os.Getenv("JXB_DB_PATH"))
		if rel == "" {
			rel = filepath.Join("data", "jingxiaobao.db")
		}
		path := rel
		if !filepath.IsAbs(path) {
			path = filepath.Join(rootDir, path)
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		dsn := path + "?_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)"
		gdb, err = gorm.Open(sqlite.Open(dsn), cfg)
	default:
		return fmt.Errorf("不支持的 JXB_DB_DRIVER=%s（用 sqlite 或 postgres）", driver)
	}
	if err != nil {
		return err
	}
	if err := gdb.AutoMigrate(
		&DBSetting{},
		&DBAuthProfile{},
		&DBSavedRequest{},
		&DBRequestGroup{},
		&DBRequestGroupItem{},
		&DBParamEndpoint{},
		&DBDeletedRequest{},
		&DBAutoReserveJob{},
		&DBAutoReserveJobOrg{},
		&DBAutoReserveLog{},
		&DBAutoReserveDone{},
		&DBAutoReserveDrySeen{},
		&DBAutoReserveActivity{},
		&DBAutoReserveBreaker{},
		&DBMeta{},
	); err != nil {
		return fmt.Errorf("AutoMigrate: %w", err)
	}
	appDBMu.Lock()
	appDB = gdb
	appDBMu.Unlock()
	log.Printf("database ready driver=%s", driver)
	return nil
}

func dbSQLitePath() string {
	rel := strings.TrimSpace(os.Getenv("JXB_DB_PATH"))
	if rel == "" {
		rel = filepath.Join("data", "jingxiaobao.db")
	}
	if filepath.IsAbs(rel) {
		return rel
	}
	return filepath.Join(rootDir, rel)
}
