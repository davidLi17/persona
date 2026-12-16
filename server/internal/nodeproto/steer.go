package nodeproto

// SessionSteer enables an explicit queue or steer choice on session.send.
const SessionSteer = "session_steer_v1"

func init() { Announced = append(Announced, SessionSteer) }
