package dispatcher

import (
	"context"

	"github.com/noschvie/phylax-syslog-service/internal/config"
	"github.com/noschvie/phylax-syslog-service/internal/logging"
	"github.com/noschvie/phylax-syslog-service/internal/message"
	"github.com/noschvie/phylax-syslog-service/internal/writer"
)

// Dispatcher routes parsed syslog messages to appropriate handlers
// (logger, database writer, file writer, etc.)
type Dispatcher struct {
	config     *config.Config
	logger     *logging.Logger
	fileWriter *writer.FileWriter
}

// New creates a new Dispatcher.
func New(cfg *config.Config, logger *logging.Logger, fileWriter *writer.FileWriter) *Dispatcher {
	return &Dispatcher{
		config:     cfg,
		logger:     logger,
		fileWriter: fileWriter,
	}
}

// HandleMessage processes an incoming datagram:
// 1. Parses the message
// 2. Routes to appropriate handlers (logger, database, file rotation, metrics)
func (d *Dispatcher) HandleMessage(ctx context.Context, dg *message.Datagram) {
	// Convert bytes to string
	payload := string(dg.Payload)

	// Parse the message
	msg := message.Parse(payload, dg.ReceivedAt)
	if msg == nil {
		d.logger.Error("failed to parse message")
		// TODO: increment error metrics
		return
	}

	// Log the parsed message (for JSON/text output) to stdout
	output := msg.FormatOutput(d.config.SyslogLogFormat)
	d.logger.Info(output)

	// Write to log file
	if d.fileWriter != nil {
		if err := d.fileWriter.WriteMessage(msg.Hostname, output); err != nil {
			d.logger.Error("failed to write message to file", logging.Any("hostname", msg.Hostname), logging.Any("error", err))
		}
	}

	// TODO: Route to database writer (if enabled)
	// TODO: Update metrics
}

// Flush ensures all pending writes are flushed.
func (d *Dispatcher) Flush() error {
	if d.fileWriter != nil {
		return d.fileWriter.Flush()
	}
	return nil
}

// Stop gracefully stops the dispatcher and its components.
func (d *Dispatcher) Stop() error {
	if d.fileWriter != nil {
		return d.fileWriter.Stop()
	}
	return nil
}
