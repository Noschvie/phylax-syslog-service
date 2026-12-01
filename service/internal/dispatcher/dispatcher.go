package dispatcher

import (
	"context"

	"github.com/noschvie/phylax-syslog-service/internal/config"
	"github.com/noschvie/phylax-syslog-service/internal/database"
	"github.com/noschvie/phylax-syslog-service/internal/logging"
	"github.com/noschvie/phylax-syslog-service/internal/message"
	"github.com/noschvie/phylax-syslog-service/internal/metrics"
	"github.com/noschvie/phylax-syslog-service/internal/writer"
)

// Dispatcher routes parsed syslog messages to appropriate handlers
// (logger, database writer, file writer, etc.)
type Dispatcher struct {
	config     *config.Config
	logger     *logging.Logger
	fileWriter *writer.FileWriter
	dbWriter   *database.Writer
}

// New creates a new Dispatcher.
func New(cfg *config.Config, logger *logging.Logger, fileWriter *writer.FileWriter, dbWriter *database.Writer) *Dispatcher {
	return &Dispatcher{
		config:     cfg,
		logger:     logger,
		fileWriter: fileWriter,
		dbWriter:   dbWriter,
	}
}

// HandleMessage processes an incoming datagram:
// 1. Parses the message
// 2. Routes to appropriate handlers (logger, database, file rotation, metrics)
func (d *Dispatcher) HandleMessage(ctx context.Context, dg *message.Datagram) {
	// Decode like Node.js (invalid UTF-8 becomes U+FFFD) and parse; Parse
	// always returns a message, unknown formats become "fallback"
	msg := message.Parse(message.DecodeUTF8(dg.Payload), dg.ReceivedAt, dg.RemoteAddr)
	metrics.MessagesReceived.WithLabelValues(msg.Format).Inc()

	output := msg.FormatLine(d.config.SyslogLogFormat)
	d.logger.Debug("Message received", logging.Any("hostname", msg.Hostname), logging.Any("format", msg.Format))

	// Write to log file
	if d.fileWriter != nil {
		if err := d.fileWriter.WriteMessage(msg.Hostname, output); err != nil {
			d.logger.Error("failed to write message to file", logging.Any("hostname", msg.Hostname), logging.Any("error", err))
		}
	}

	// Write to database
	if d.dbWriter != nil && d.config.SyslogDBEnabled {
		d.dbWriter.Add(msg)
	}
}

// Flush ensures all pending writes are flushed.
func (d *Dispatcher) Flush() error {
	if d.fileWriter != nil {
		if err := d.fileWriter.Flush(); err != nil {
			return err
		}
	}
	if d.dbWriter != nil {
		if _, err := d.dbWriter.Flush(); err != nil {
			return err
		}
	}
	return nil
}

// Stop gracefully stops the dispatcher and its components.
func (d *Dispatcher) Stop() error {
	if d.fileWriter != nil {
		if err := d.fileWriter.Stop(); err != nil {
			d.logger.Warn("failed to stop file writer", logging.Any("error", err))
		}
	}
	if d.dbWriter != nil {
		if err := d.dbWriter.Stop(); err != nil {
			d.logger.Warn("failed to stop database writer", logging.Any("error", err))
		}
	}
	return nil
}
