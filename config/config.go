package config

import (
	"fmt"
	"io/ioutil"

	"gopkg.in/yaml.v2"
)

type ConfigStruct struct {
	Mysql struct {
		Host        string `yaml:"host"`
		Port        string `yaml:"port"`
		DbName      string `yaml:"dbName"`
		Username    string `yaml:"username"`
		Password    string `yaml:"password"`
		Parameter   string `yaml:"parameter"`
		TablePrefix string `yaml:"tablePrefix"`
	}

	Transparency struct {
		Domain string `yaml:"domain"`
		Token  string `yaml:"token"`
	}

	Ziqing struct {
		Domain string `yaml:"domain"`
		Token  string `yaml:"token"`
	}

	Logger struct {
		LogLevel string `yaml:"logLevel"`
		LogPath  string `yaml:"logPath"`
	}
}

var Config = new(ConfigStruct)

func LoadConfig() {
	yamlFile, err := ioutil.ReadFile("./config/config.yml")
	if err != nil {
		fmt.Printf("Load config error: %v ", err)
		return
	}
	err = yaml.Unmarshal(yamlFile, Config)
	if err != nil {
		fmt.Printf("Config unmarshal error: %v", err)
	}
}
