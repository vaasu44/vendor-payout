package main

import (
	"context"
	"log"
	"os"
	"time"

	"vendorpayout/internal/handler"
	"vendorpayout/internal/repository"
	"vendorpayout/internal/service"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/labstack/echo/v4"
	"github.com/labstack/echo/v4/middleware"
)

func main() {
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, os.Getenv("DATABASE_URL"))
	if err != nil {
		log.Fatal(err)
	}
	for i := 0; i < 20; i++ { // wait for DB
		if err = pool.Ping(ctx); err == nil {
			break
		}
		time.Sleep(time.Second)
	}
	if err != nil {
		log.Fatal(err)
	}
	repo := repository.New(pool)
	if err := repo.Migrate(ctx); err != nil {
		log.Fatal(err)
	}

	e := echo.New()
	e.Use(middleware.Recover(), middleware.Logger(), middleware.CORS())
	handler.New(service.New(repo)).Register(e)
	e.Logger.Fatal(e.Start(":8080"))
}
