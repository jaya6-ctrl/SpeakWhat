export interface User {
  id: string
  username: string
  nickname: string
}

export interface Room {
  id: string
  room_number: string
  name: string
  host_user_id: string
  max_participants: number
  status: string
  created_at: string
}

export interface JoinResult {
  room: Room
  role: 'host' | 'participant'
  room_token: string
  livekit_token: string
}

export interface ChatMessage {
  id: string
  user_id: string
  nickname: string
  type: 'text' | 'system'
  content: string
  created_at: string
}

export interface PresenceUser {
  user_id: string
  nickname: string
  role: 'host' | 'participant'
  muted: boolean
  voice_muted: boolean
}

export interface CreateRoomResult {
  room_number: string
  room: Room
}
