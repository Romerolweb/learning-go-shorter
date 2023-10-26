package model

import (
	"fmt"
	"os"

	"github.com/joho/godotenv"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// function that imports db variables from a .env file located in the root folder.
func init() {
	err := godotenv.Load()
	if err != nil {
		Log(err)
	}
}

const (
	host     = "database-three.ceegjssljqov.us-east-2.rds.amazonaws.com"
	port     = "5432"
	user     = "postgres"
	password = "PasantesFet"
	dbname   = "three"
)

var db *gorm.DB

type Goly struct {
	ID       uint64 `json:"id" gorm:"primaryKey"`
	Redirect string `json:"redirect"`
	Goly     string `json:"goly" gorm:"unique;not null"`
	Clicked  uint64 `json:"clicked"`
	Random   bool   `json:"random"`
}

func Setup() {

	//use the variablese from the .env file to connect to the database using gorm
	// fmt.Println(os.Getenv("DB_HOST"))

	// dsn := fmt.Sprintf("host=%s port=%s user=%s password=%s dbname=%s sslmode=disable", os.Getenv("DB_HOST"), os.Getenv("DB_PORT"), os.Getenv("DB_USER"), os.Getenv("DB_PASSWORD"XXXXXXXXXXXXX"DB_NAME"))
	// fmt.Println(dsn)
	// var err error

	dsn := fmt.Sprintf("host=%s port=%s user=%s password=%s dbname=%s sslmode=disable", host, port, user, password, dbname)

	var err error
	db, err = gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		panic(err)
	}

	err = db.AutoMigrate(&Goly{})
	Log(err)
}

// log function
func Log(err error) {
	if err != nil {
		// Log the error to a file
		f, err := os.OpenFile("error.log", os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
		if err != nil {
			panic(err)
		}
		defer f.Close()

		if _, err = f.WriteString(err.Error() + "\n"); err != nil {
			panic(err)
		}
	}
}
