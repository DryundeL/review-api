package consumer

// PointsConfig holds points per activity; 0 turns the points off, not the achievements.
type PointsConfig struct {
	ReviewPublish int
	ReviewsPerDay int
	LikeGiven     int
	LikeReceived  int
	Follower      int
}
