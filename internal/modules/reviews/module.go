package reviews

import (
	"context"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/labstack/echo/v4"
	"github.com/redis/go-redis/v9"

	catalogcontract "review-api/internal/modules/catalog/contract"
	"review-api/internal/modules/reviews/contract"
	"review-api/internal/modules/reviews/internal/application/command"
	"review-api/internal/modules/reviews/internal/application/ports"
	"review-api/internal/modules/reviews/internal/application/query"
	reviewshttp "review-api/internal/modules/reviews/internal/delivery/http"
	outboxpub "review-api/internal/modules/reviews/internal/infrastructure/outbox"
	"review-api/internal/modules/reviews/internal/infrastructure/read"
	"review-api/internal/modules/reviews/internal/infrastructure/write"
	"review-api/internal/platform/outbox"
	"review-api/internal/platform/ratelimit"
	"review-api/internal/platform/transaction"
)

type UserResolver interface {
	UserID(ctx context.Context, telegramID int64) (uuid.UUID, error)
}

// UltimateLookup tells whether a user has a paid subscription (billing).
type UltimateLookup interface {
	IsUltimate(ctx context.Context, userID uuid.UUID) (bool, error)
}

type Dependencies struct {
	Pool                *pgxpool.Pool
	Redis               *redis.Client
	Admin               echo.MiddlewareFunc
	Auth                echo.MiddlewareFunc
	Users               UserResolver
	ReportHideThreshold int
	// Ultimate is optional; without it every author has the ordinary text limit.
	Ultimate UltimateLookup
	// Images is optional; without it no text may have photos.
	Images command.PhotoStore
}

type Module struct {
	createComment *command.CreateCommentHandler
	editComment   *command.EditCommentHandler
	listComments  *query.ListCommentsHandler
	comments      *read.ReviewRepository

	list          *query.ListTypesHandler
	update        *command.UpdateTypeHandler
	createReview  *command.CreateReviewHandler
	saveDraft     *command.SaveDraftHandler
	publishReview *command.PublishReviewHandler
	editorReview  *query.EditorReviewHandler
	deleteReview  *command.DeleteReviewHandler
	getReview     *query.GetReviewHandler
	listReviews   *query.ListReviewsHandler
	mediaRating   *query.MediaRatingHandler
	ratings       ports.RatingReader
	voteReview    *command.VoteReviewHandler
	viewReview    *command.ViewReviewHandler
	listReasons   *query.ListReasonsHandler
	createReport  *command.CreateReportHandler
	reported      *query.ReportedReviewsHandler
	types         *read.Repository
	users         UserResolver
	admin         echo.MiddlewareFunc
	auth          echo.MiddlewareFunc
	guestViews    echo.MiddlewareFunc
}

func New(deps Dependencies) *Module {
	typeReader := read.NewRepository(deps.Pool)
	typeWriter := write.NewRepository(deps.Pool)
	reviewWriter := write.NewReviewRepository(deps.Pool)
	reviewReader := read.NewReviewRepository(deps.Pool)
	tx := transaction.NewPgxManager(deps.Pool)
	pub := outboxpub.New(outbox.NewStore(deps.Pool))
	threshold := deps.ReportHideThreshold
	if threshold < 1 {
		threshold = 10
	}
	return &Module{
		createComment: command.NewCreateCommentHandler(reviewWriter, reviewReader, tx, pub),
		editComment:   command.NewEditCommentHandler(reviewWriter, reviewReader, tx),
		listComments:  query.NewListCommentsHandler(reviewReader),
		comments:      reviewReader,

		list:          query.NewListTypesHandler(typeReader),
		update:        command.NewUpdateTypeHandler(typeWriter),
		createReview:  command.NewCreateReviewHandler(reviewWriter, reviewReader, tx, deps.Ultimate, deps.Images),
		saveDraft:     command.NewSaveDraftHandler(reviewWriter, reviewReader, tx, deps.Ultimate, deps.Images),
		publishReview: command.NewPublishReviewHandler(reviewWriter, reviewReader, tx, pub, deps.Images),
		editorReview:  query.NewEditorReviewHandler(reviewReader),
		deleteReview:  command.NewDeleteReviewHandler(reviewWriter, tx, deps.Images),
		getReview:     query.NewGetReviewHandler(reviewReader),
		listReviews:   query.NewListReviewsHandler(reviewReader),
		mediaRating:   query.NewMediaRatingHandler(reviewReader),
		ratings:       reviewReader,
		voteReview:    command.NewVoteReviewHandler(reviewWriter, tx, pub),
		viewReview:    command.NewViewReviewHandler(reviewWriter, tx, pub),
		listReasons:   query.NewListReasonsHandler(typeReader),
		createReport:  command.NewCreateReportHandler(reviewWriter, typeReader, tx, pub, threshold),
		reported:      query.NewReportedReviewsHandler(reviewReader),
		types:         typeReader,
		users:         deps.Users,
		admin:         deps.Admin,
		auth:          deps.Auth,
		guestViews:    ratelimit.GuestViews(deps.Redis),
	}
}

func (m *Module) RequireActiveTypes(ctx context.Context, codes []string) error {
	if m == nil || m.types == nil {
		return contract.FieldError{Field: "type"}
	}
	return m.types.RequireActive(ctx, codes)
}

// RequireActiveReportReason checks a report reason code from the shared report_reasons dictionary.
func (m *Module) RequireActiveReportReason(ctx context.Context, code string) error {
	code = strings.TrimSpace(code)
	if m == nil || m.types == nil || code == "" {
		return contract.FieldError{Field: "reasonCode"}
	}
	ok, err := m.types.IsActive(ctx, code)
	if err != nil {
		return err
	}
	if !ok {
		return contract.FieldError{Field: "reasonCode"}
	}
	return nil
}

// MediaRating returns the average published rating of a work (catalog detail).
func (m *Module) MediaRating(ctx context.Context, media catalogcontract.Key) (contract.MediaRating, error) {
	if m == nil || m.mediaRating == nil {
		return contract.MediaRating{}, contract.ErrInvalid
	}
	return m.mediaRating.Handle(ctx, media)
}

// UserMediaRatings returns the ratings from the user's published reviews of the given works
// (library entries). Works without a published review are absent.
func (m *Module) UserMediaRatings(ctx context.Context, userID uuid.UUID, media []catalogcontract.Key) (map[catalogcontract.Key]contract.UserRating, error) {
	if m == nil || m.ratings == nil {
		return nil, contract.ErrInvalid
	}
	return m.ratings.UserMediaRatings(ctx, userID, media)
}

// PublishedReviewRef returns author/title for a published review (notification consumers).
func (m *Module) PublishedReviewRef(ctx context.Context, reviewID uuid.UUID) (contract.ReviewRef, error) {
	if m == nil || m.getReview == nil || reviewID == uuid.Nil {
		return contract.ReviewRef{}, contract.ErrNotFound
	}
	item, err := m.getReview.Handle(ctx, reviewID, uuid.Nil)
	if err != nil {
		return contract.ReviewRef{}, err
	}
	if item.Status != "published" {
		return contract.ReviewRef{}, contract.ErrNotFound
	}
	return contract.ReviewRef{
		ID:       item.ID,
		AuthorID: item.AuthorID,
		Title:    item.Title,
	}, nil
}

func (m *Module) statusCatalog() reviewshttp.StatusCatalog {
	return reviewshttp.StatusCatalog{
		Publication: statusItems(PublicationStatuses()),
		Release:     statusItems(ReleaseStatuses()),
	}
}

func statusItems(items []Status) []reviewshttp.StatusItem {
	out := make([]reviewshttp.StatusItem, 0, len(items))
	for _, item := range items {
		out = append(out, reviewshttp.StatusItem{Code: item.Code, Label: item.Label, LabelEn: item.LabelEn})
	}
	return out
}

func (m *Module) Name() string { return "reviews" }

func (m *Module) RegisterHTTP(g *echo.Group, profileAccess echo.MiddlewareFunc) {
	reviewshttp.Register(g, reviewshttp.NewHandler(reviewshttp.HandlerDeps{
		CreateComment: m.createComment,
		EditComment:   m.editComment,
		ListComments:  m.listComments,

		ListTypes:     m.list,
		UpdateType:    m.update,
		Statuses:      m.statusCatalog(),
		CreateReview:  m.createReview,
		SaveDraft:     m.saveDraft,
		PublishReview: m.publishReview,
		EditorReview:  m.editorReview,
		DeleteReview:  m.deleteReview,
		GetReview:     m.getReview,
		ListReviews:   m.listReviews,
		VoteReview:    m.voteReview,
		ViewReview:    m.viewReview,
		ListReasons:   m.listReasons,
		CreateReport:  m.createReport,
		Reported:      m.reported,
		Users:         m.users,
	}), m.admin, m.auth, m.guestViews, profileAccess)
}

func (m *Module) CommentNotificationRef(ctx context.Context, commentID uuid.UUID) (contract.CommentNotificationRef, error) {
	return m.comments.CommentNotificationRef(ctx, commentID)
}
