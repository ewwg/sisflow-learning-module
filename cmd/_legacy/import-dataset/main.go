package main


import (
	"encoding/json"
	"fmt"
	"os"

"github.com/sisflow/learning-module/database"
)



type DatasetConfig struct {

	Name string `json:"name"`

	Description string `json:"description"`

	Locations []LocationConfig `json:"locations"`

}



type LocationConfig struct {

	Path string `json:"path"`

}



func main() {


	db,err:=
		database.OpenDatabase()

//	if err != nil {
//		panic(err)
	//}
if err != nil {
    panic(err)
}


err =
    database.CreateSchema(db)


if err != nil {
    panic(err)
}

	defer db.Close()



	file, err :=
		os.ReadFile(
			"datasets.json",
		)


	if err != nil {
		panic(err)
	}



	var configs []DatasetConfig


	err =
		json.Unmarshal(
			file,
			&configs,
		)


	if err != nil {
		panic(err)
	}



	for _, cfg := range configs {


		fmt.Println(
			"Dataset:",
			cfg.Name,
		)



		datasetID, err :=
			database.AddDataset(
				db,
				database.Dataset{

					Name:
					cfg.Name,

					Description:
					cfg.Description,
				},
			)



		if err != nil {

			panic(err)

		}



		fmt.Println(
			" created id:",
			datasetID,
		)



		for _, loc := range cfg.Locations {



			locationID, err :=
				database.AddDatasetLocation(
					db,
					database.DatasetLocation{

						DatasetID:
						datasetID,

						RootPath:
						loc.Path,
					},
				)



			if err != nil {

				panic(err)

			}



			fmt.Println(
				" location:",
				locationID,
				loc.Path,
			)

		}

	}

}