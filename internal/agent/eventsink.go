package agent

type MultiEventSink struct {
	sinks []EventSink
}

func NewMultiEventSink(sinks ...EventSink) EventSink {
	filtered := make([]EventSink, 0, len(sinks))
	for _, sink := range sinks {
		if sink != nil {
			filtered = append(filtered, sink)
		}
	}
	if len(filtered) == 0 {
		return nil
	}
	return &MultiEventSink{sinks: filtered}
}

func (s *MultiEventSink) WriteEvent(event Event) error {
	if s == nil {
		return nil
	}
	for _, sink := range s.sinks {
		if sink == nil {
			continue
		}
		if err := sink.WriteEvent(event); err != nil {
			return err
		}
	}
	return nil
}
