package contract

// EventFollowed: a follow appeared. Payload: followerId, followeeId; after the owner approved a
// request also approved="true" and notificationId, a stable ID for the requester's notification.
const EventFollowed = "user.followed"
const EventFollowRequested = "user.follow_requested"
