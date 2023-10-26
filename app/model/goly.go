package model

func GetAllGolies() ([]Goly, error) {
	var golies []Goly
	err := db.Find(&golies).Error

	return golies, err
}

func GetGoly(id uint64) (Goly, error) {
	var goly Goly
	err := db.First(&goly, id).Error

	return goly, err
}

func CreateGol(goly Goly) error {
	err := db.Create(&goly).Error

	return err
}

func UpdateGoly(goly Goly) error {
	err := db.Save(&goly).Error

	return err
}

func DeleteGoly(id uint64) error {
	var goly Goly
	err := db.Delete(&goly, id).Error

	return err
}

func FindByGolyUrl(url string) (Goly, error) {
	var goly Goly
	err := db.Where("goly = ?", url).First(&goly).Error

	return goly, err
}
