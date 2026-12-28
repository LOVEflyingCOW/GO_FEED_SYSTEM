package comment

import (
	"context"
	"errors"
	"log"
	"regexp"
	"strings"
	"unicode/utf8"

	"feedsystem_video_go/internal/account"
	"feedsystem_video_go/internal/apierror"
	"feedsystem_video_go/internal/message"
	"feedsystem_video_go/internal/moderation"
	mqcomment "feedsystem_video_go/internal/mq/comment"
	"feedsystem_video_go/internal/pkg/logger"
	"feedsystem_video_go/internal/sse"
	"feedsystem_video_go/internal/video"

	"gorm.io/gorm"
)

// mentionRegex 提取 @提及用户的规则，提升为包级变量避免每次调用重复编译
var mentionRegex = regexp.MustCompile(`@([\p{Han}\w]+)`)

// CommentPublisher 评论消息发布接口，用于将评论写入异步发布到消息队列
type CommentPublisher interface {
	PublishCreate(comment mqcomment.CommentMessage) error
	PublishDelete(comment mqcomment.CommentMessage) error
}

// CommentService 评论业务逻辑层
type CommentService struct {
	commentRepository CommentRepo
	accountRepository account.AccountRepo
	videoRepository   video.VideoRepo
	messageRepository *message.MessageRepository
	publisher         CommentPublisher
	hub               *sse.Hub
	moderationAuditor moderation.Auditor
}

// NewCommentService 创建评论Service实例
func NewCommentService(commentRepository CommentRepo, accountRepository account.AccountRepo, videoRepository video.VideoRepo) *CommentService {
	return &CommentService{
		commentRepository: commentRepository,
		accountRepository: accountRepository,
		videoRepository:   videoRepository,
	}
}

// SetPublisher 注入消息发布器；未注入时评论写操作不发布消息
func (cs *CommentService) SetPublisher(p CommentPublisher) {
	cs.publisher = p
}

// SetMessageRepository 注入私信仓库；未注入时评论创建不生成视频消息
func (cs *CommentService) SetMessageRepository(mr *message.MessageRepository) {
	cs.messageRepository = mr
}

// SetHub 注入SSE Hub；未注入时评论创建不推送实时提醒
func (cs *CommentService) SetHub(hub *sse.Hub) {
	cs.hub = hub
}

// SetModerationAuditor 注入机器审核器；未注入时评论发布后不做内容审核
func (cs *CommentService) SetModerationAuditor(auditor moderation.Auditor) {
	cs.moderationAuditor = auditor
}

func (cs *CommentService) publishComment(c *Comment) {
	if cs.publisher == nil {
		return
	}

	msg := mqcomment.CommentMessage{
		ID:        c.ID,
		AccountID: c.AccountID,
		VideoID:   c.VideoID,
		Content:   c.Content,
		ReplyTo:   c.ReplyTo,
		Mentioned: c.Mentioned,
	}

	if err := cs.publisher.PublishCreate(msg); err != nil {
		logger.Warn("CommentService", "publish comment create failed: %v", err)
	}
}

func (cs *CommentService) publishDeleteComment(c *Comment) {
	if cs.publisher == nil {
		return
	}

	msg := mqcomment.CommentMessage{
		ID:        c.ID,
		AccountID: c.AccountID,
		VideoID:   c.VideoID,
		Content:   c.Content,
		ReplyTo:   c.ReplyTo,
		Mentioned: c.Mentioned,
	}

	if err := cs.publisher.PublishDelete(msg); err != nil {
		logger.Warn("CommentService", "publish comment delete failed: %v", err)
	}
}

// createMentionMessages 为评论中被 @的用户各生成一条视频消息记录，
// 并对在线用户实时推送 mention 通知。
func (cs *CommentService) createMentionMessages(ctx context.Context, c *Comment, v *video.Video, usernames []string, senderUsername string) {
	if len(usernames) == 0 {
		return
	}

	accounts, err := cs.accountRepository.FindByUsernames(ctx, usernames)
	if err != nil {
		logger.Warn("CommentService", "failed to resolve mention usernames: %v", err)
		return
	}

	for _, acc := range accounts {
		if acc == nil || acc.ID == c.AccountID {
			continue
		}

		if cs.messageRepository != nil && v != nil {
			msg := &message.Message{
				SenderID:   c.AccountID,
				ReceiverID: acc.ID,
				Type:       message.MessageTypeVideoMention,
				Content:    c.Content,
				VideoID:    c.VideoID,
				CommentID:  c.ID,
				Title:      v.Title,
				CoverURL:   v.CoverURL,
				IsRead:     false,
			}
			if err := cs.messageRepository.SendMessage(ctx, msg); err != nil {
				logger.Warn("CommentService", "failed to create video mention message: %v", err)
			}
		}

		if cs.hub != nil {
			cs.hub.SendTo(acc.ID, sse.Notification{
				Type:   "mention",
				FromID: c.AccountID,
				From:   senderUsername,
				Content: map[string]interface{}{
					"video_id":   c.VideoID,
					"comment_id": c.ID,
					"content":    c.Content,
				},
			})
		}
	}
}

// MaxContentLength 是单条评论的字符上限
const MaxContentLength = 500

// validateContent 校验评论内容：不能为空白，且不超过长度上限
func validateContent(content string) error {
	if strings.TrimSpace(content) == "" {
		return apierror.ErrContentRequired
	}
	if utf8.RuneCountInString(content) > MaxContentLength {
		return apierror.ErrContentTooLong
	}
	return nil
}

// CreateComment 创建评论
func (cs *CommentService) CreateComment(ctx context.Context, accountID, videoID uint, content string, replyTo uint) (*CreateCommentResponse, error) {
	// 参数校验
	if err := validateContent(content); err != nil {
		return nil, err
	}

	// 校验视频是否存在
	v, err := cs.videoRepository.FindByID(ctx, videoID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, apierror.ErrVideoNotFound
		}
		return nil, err
	}

	// 校验回复目标：评论必须存在，且属于同一个视频
	if replyTo > 0 {
		parent, err := cs.commentRepository.FindByID(ctx, replyTo)
		if err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil, apierror.ErrReplyToNotFound
			}
			return nil, err
		}
		if parent.VideoID != videoID {
			return nil, apierror.ErrReplyVideoMismatch
		}
	}

	// 提取 @提及用户
	mentionedUsernames := extractMentionUsernames(content)
	mentioned := strings.Join(mentionedUsernames, ",")

	// 获取发送者信息
	acc, err := cs.accountRepository.FindByID(ctx, accountID)
	if err != nil {
		return nil, err
	}

	// 创建评论
	comment := &Comment{
		AccountID: accountID,
		VideoID:   videoID,
		Content:   content,
		ReplyTo:   replyTo,
		Mentioned: mentioned,
	}

	if err := cs.commentRepository.CreateComment(ctx, comment); err != nil {
		return nil, err
	}

	// 更新视频评论数
	if err := cs.videoRepository.IncreaseCommentCount(ctx, videoID); err != nil {
		log.Printf("[WARN] [CommentService] failed to increase comment count: %v", err)
	}

	// 为被 @用户生成视频消息并推送实时提醒
	cs.createMentionMessages(ctx, comment, v, mentionedUsernames, acc.Username)

	// 发布评论创建消息
	cs.publishComment(comment)

	// 异步机器内容审核（可选，未注入审核器时跳过）
	if cs.moderationAuditor != nil {
		go func() {
			cs.moderationAuditor.AuditContent(context.Background(), moderation.TargetComment, comment.ID, comment.Content)
		}()
	}

	return &CreateCommentResponse{
		ID:        comment.ID,
		AccountID: comment.AccountID,
		Username:  acc.Username,
		AvatarURL: acc.AvatarURL,
		VideoID:   comment.VideoID,
		Content:   comment.Content,
		ReplyTo:   comment.ReplyTo,
		CreatedAt: comment.CreatedAt,
	}, nil
}

// DeleteComment 删除评论
func (cs *CommentService) DeleteComment(ctx context.Context, commentID, accountID uint) error {
	// 查询评论
	comment, err := cs.commentRepository.FindByID(ctx, commentID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return apierror.ErrCommentNotFound
		}
		return err
	}

	// 权限校验：只有评论作者可以删除
	if comment.AccountID != accountID {
		return apierror.ErrAccessDenied
	}

	// 连同回复一起删除，并按实际删除的条数递减评论数
	deleted, err := cs.commentRepository.DeleteComment(ctx, commentID)
	if err != nil {
		return err
	}
	if deleted > 0 {
		if err := cs.videoRepository.UpdateVideo(ctx, comment.VideoID, map[string]interface{}{
			"comment_count": gorm.Expr("comment_count - ?", deleted),
		}); err != nil {
			logger.Warn("CommentService", "failed to decrease comment count by %d: %v", deleted, err)
		}
	}

	// 发布评论删除消息
	cs.publishDeleteComment(comment)

	return nil
}

// ListComments 获取评论列表
func (cs *CommentService) ListComments(ctx context.Context, videoID uint, page, limit int) (*ListCommentResponse, error) {
	// 参数校验
	if page < 1 {
		page = 1
	}
	if limit < 1 || limit > 100 {
		limit = 20
	}

	// 查询评论（1次查询）
	comments, total, err := cs.commentRepository.FindByVideoID(ctx, videoID, page, limit)
	if err != nil {
		return nil, err
	}

	if len(comments) == 0 {
		return &ListCommentResponse{
			Comments: []CommentWithUser{},
			Total:    total,
		}, nil
	}

	// 收集所有需要查询的用户ID和父评论ID
	accountIDMap := make(map[uint]bool)
	replyToIDMap := make(map[uint]bool)

	for _, c := range comments {
		accountIDMap[c.AccountID] = true
		if c.ReplyTo > 0 {
			replyToIDMap[c.ReplyTo] = true
		}
	}

	// 将map转换为切片
	accountIDs := make([]uint, 0, len(accountIDMap))
	for id := range accountIDMap {
		accountIDs = append(accountIDs, id)
	}

	replyToIDs := make([]uint, 0, len(replyToIDMap))
	for id := range replyToIDMap {
		replyToIDs = append(replyToIDs, id)
	}

	// 批量查询所有用户（1次查询）
	accountMap := make(map[uint]*account.Account)
	if len(accountIDs) > 0 {
		accounts, err := cs.accountRepository.FindByIDs(ctx, accountIDs)
		if err != nil {
			logger.Warn("CommentService", "failed to find accounts: %v", err)
		} else {
			for _, acc := range accounts {
				accountMap[acc.ID] = acc
			}
		}
	}

	// 批量查询所有父评论（1次查询）
	parentCommentMap := make(map[uint]*Comment)
	if len(replyToIDs) > 0 {
		parentComments, err := cs.commentRepository.FindByIDs(ctx, replyToIDs)
		if err != nil {
			logger.Warn("CommentService", "failed to find parent comments: %v", err)
		} else {
			for _, pc := range parentComments {
				parentCommentMap[pc.ID] = pc
				// 如果父评论的用户还没查询，添加到查询列表
				if !accountIDMap[pc.AccountID] {
					accountIDs = append(accountIDs, pc.AccountID) //accountids被加长，需要补充map
					accountIDMap[pc.AccountID] = true
				}
			}
		}
	}

	// 补充查询父评论的用户（最多1次查询）
	if len(accountIDs) > len(accountMap) {
		var missingAccountIDs []uint
		for id := range accountIDMap {
			if _, exists := accountMap[id]; !exists {
				missingAccountIDs = append(missingAccountIDs, id)
			}
		}
		if len(missingAccountIDs) > 0 {
			accounts, err := cs.accountRepository.FindByIDs(ctx, missingAccountIDs)
			if err == nil {
				for _, acc := range accounts {
					accountMap[acc.ID] = acc
				}
			}
		}
	}

	// 组装响应（无需额外查询）
	commentResponses := make([]CommentWithUser, 0, len(comments))
	for _, c := range comments {
		acc, exists := accountMap[c.AccountID]
		if !exists || acc == nil {
			continue
		}

		var replyToUser ReplyUser
		if c.ReplyTo > 0 {
			// 去父评论map里找：被回复的那条评论存在吗
			if parentComment, exists := parentCommentMap[c.ReplyTo]; exists {
				// 找到了父评论 → 再拿这个父评论的发布者
				// 去用户map里找：这个人存在吗？
				if replyAccount, exists := accountMap[parentComment.AccountID]; exists {
					replyToUser = ReplyUser{
						ID:        replyAccount.ID,
						Username:  replyAccount.Username,
						AvatarURL: replyAccount.AvatarURL,
					}
				}
			}
		}

		commentResponses = append(commentResponses, CommentWithUser{
			ID:          c.ID,
			AccountID:   c.AccountID,
			Username:    acc.Username,
			AvatarURL:   acc.AvatarURL,
			VideoID:     c.VideoID,
			Content:     c.Content,
			ReplyTo:     c.ReplyTo,
			ReplyToUser: replyToUser,
			CreatedAt:   c.CreatedAt,
		})
	}

	return &ListCommentResponse{
		Comments: commentResponses,
		Total:    total,
	}, nil
}

// extractMentions 提取评论中的 @提及用户
// "@张三 @李四 这个视频太好看了！"提出"张三,李四"
func extractMentions(content string) string {
	return strings.Join(extractMentionUsernames(content), ",")
}

// extractMentionUsernames 提取评论中 @提及的用户名列表（去重、保序）
func extractMentionUsernames(content string) []string {
	matches := mentionRegex.FindAllStringSubmatch(content, -1)
	seen := make(map[string]bool)
	var mentions []string
	for _, match := range matches {
		if len(match) > 1 {
			name := match[1]
			if !seen[name] {
				seen[name] = true
				mentions = append(mentions, name)
			}
		}
	}
	return mentions
}
