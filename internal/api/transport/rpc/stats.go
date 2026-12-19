package rpc

func (s *server) stats() object {
	var users, assistants, results, calls int
	var input, output, read, write int
	var cost float64
	for _, m := range s.history {
		switch m.Role {
		case "user":
			users++
		case "assistant":
			assistants++
			for _, b := range m.Content {
				if b.Type == "toolCall" {
					calls++
				}
			}
			if u := m.Usage; u != nil {
				if u.Cost != nil {
					cost += u.Cost.Total
				}
				input += u.Input
				output += u.Output
				read += u.CacheRead
				write += u.CacheWrite
			}
		case "toolResult":
			results++
		}
	}
	return object{
		"sessionId": s.state.ID, "sessionFile": s.state.Path,
		"cost": cost, "totalMessages": len(s.history), "userMessages": users, "assistantMessages": assistants,
		"toolCalls": calls, "toolResults": results,
		"tokens": object{"input": input, "output": output, "cacheRead": read, "cacheWrite": write, "total": input + output + read + write},
	}
}
