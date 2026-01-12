package logger

import (
	"electricity-price-analysis/config"
	"fmt"
	"os"
	"path"
	"runtime"
	"strings"
	"time"

	"github.com/gorhill/cronexpr"
	"github.com/sirupsen/logrus"
)

var log = logrus.New()

var (
	Traceln = log.Traceln
	Tracef  = log.Tracef
	Debugf  = log.Debugf
	Infof   = log.Infof
	Warnf   = log.Warnf
	Errorf  = log.Errorf
	Panicf  = log.Panicf
	Printf  = log.Printf
	// T_withFields = log.WithFields(logrus.Fields{"animal": "walrus", "number": 0}).Trace
)

func filePathPretty(f *runtime.Frame) (string, string) {
	s := strings.Split(f.Function, ".")
	funcname := fmt.Sprintf("[%+v]", s[len(s)-1])
	_, filename := path.Split(f.File)
	filename = fmt.Sprintf("%+v: %+v", filename, f.Line)
	return funcname, filename
}

func Setup() {
	log.SetFormatter(&utcTextFormatter{
		TextFormatter: logrus.TextFormatter{
			ForceColors:      true,
			TimestampFormat:  "2006-01-02 15:04:05",
			FullTimestamp:    true,
			CallerPrettyfier: filePathPretty,
		},
	})

	log.SetReportCaller(true)
	logLevel := config.Config.Logger.LogLevel
	switch logLevel {
	case "Trace":
		log.Level = logrus.TraceLevel
	case "Debug":
		log.Level = logrus.DebugLevel
	case "Info":
		log.Level = logrus.InfoLevel
	case "Warn":
		log.Level = logrus.WarnLevel
	case "Error":
		log.Level = logrus.ErrorLevel
	case "Fatal":
		log.Level = logrus.FatalLevel
	case "Panic":
		log.Level = logrus.PanicLevel
	default:
		panic("LogLevel Incorrect")
	}
	createLogFile()
	go cronWorker()
}

// 自定义 Formatter，强制 UTC 时间
type utcTextFormatter struct {
	logrus.TextFormatter
}

func (f *utcTextFormatter) Format(entry *logrus.Entry) ([]byte, error) {
	entry.Time = entry.Time.UTC()
	return f.TextFormatter.Format(entry)
}

type CronJob struct {
	expr     *cronexpr.Expression
	nextTime time.Time
}

func cronWorker() {
	now := time.Now().UTC()
	expr := cronexpr.MustParse("0 0 0 * * * *")
	cronJob := &CronJob{
		expr:     expr,
		nextTime: expr.Next(now),
	}
	for {
		now = time.Now().UTC()
		log.Infof("CronJob NextTime : %v", cronJob.nextTime.Format("2006-01-02 15:04:05"))

		if cronJob.nextTime.Before(now) || cronJob.nextTime.Equal(now) {
			createLogFile()
			cronJob.nextTime = cronJob.expr.Next(now)
		}
		sleepDuration := cronJob.nextTime.Sub(now)
		if sleepDuration > 0 {
			time.Sleep(sleepDuration)
		}
	}
}

func createLogFile() {
	log.Debugf("createLogFile, run...")
	logPath := config.Config.Logger.LogPath
	if _, err := os.Stat(logPath); os.IsNotExist(err) {
		if err := os.Mkdir(logPath, 0755); err != nil {
			log.Error("Failed to create logs directory", err.Error())
		}
	}

	Y, M, D := time.Now().UTC().Date()
	logfile := fmt.Sprintf("%s/%04d%02d%02d.log", logPath, Y, M, D)
	file, err := os.OpenFile(logfile, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0666)
	if err == nil {
		log.SetOutput(file)
	} else {
		log.Error("Failed to log to file, using default stderr", err.Error())
		os.Exit(1)
	}
	log.Info("set log path at: ", logfile)
}
