package store

import (
	"database/sql"
	"errors"
	"strings"
	"time"

	"anqiong/internal/id"
	"anqiong/internal/model"
)

const competitionSelect = `SELECT c.id,c.name,c.platform,c.project_id,COALESCE(p.name,''),c.api_base,c.api_token_enc,
c.token_header,c.token_prefix,c.list_path,c.start_path,c.submit_path,c.submit_method,c.submit_content_type,
c.submit_body,c.submit_success_field,c.submit_success_value,c.flag_format,c.guide_text,c.status,
c.vpn_profile_id,c.vpn_status,c.vpn_remote,c.vpn_cidr,c.vpn_connected_at,c.vpn_last_error,
c.created_by,c.created_at,c.updated_at
FROM competitions c LEFT JOIN projects p ON p.id=c.project_id`

func scanCompetition(rows *sql.Rows) (*model.Competition, error) {
	var c model.Competition
	var tokenEnc, vpnConnected, created, updated string
	if err := rows.Scan(&c.ID, &c.Name, &c.Platform, &c.ProjectID, &c.ProjectName, &c.APIBase, &tokenEnc,
		&c.TokenHeader, &c.TokenPrefix, &c.ListPath, &c.StartPath, &c.SubmitPath, &c.SubmitMethod, &c.SubmitContentType,
		&c.SubmitBody, &c.SubmitSuccessField, &c.SubmitSuccessValue, &c.FlagFormat, &c.GuideText, &c.Status,
		&c.VPNProfileID, &c.VPNStatus, &c.VPNRemote, &c.VPNCIDR, &vpnConnected, &c.VPNLastError,
		&c.CreatedBy, &created, &updated); err != nil {
		return nil, err
	}
	c.APITokenSet = tokenEnc != ""
	c.CreatedAt = ts(created)
	c.UpdatedAt = ts(updated)
	if vpnConnected != "" {
		c.VPNConnectedAt = timePtr(ts(vpnConnected))
	}
	_ = fillCompetitionCounts(nil, &c)
	return &c, nil
}

func timePtr(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

func fillCompetitionCounts(s *Store, c *model.Competition) error {
	if s == nil {
		return nil
	}
	var count, solved, score int
	if err := s.queryRow(`SELECT COUNT(*) FROM competition_challenges WHERE competition_id=?`, c.ID).Scan(&count); err != nil {
		return err
	}
	_ = s.queryRow(`SELECT COUNT(*) FROM competition_challenges WHERE competition_id=? AND status=?`, c.ID, model.ChallengeSolved).Scan(&solved)
	_ = s.queryRow(`SELECT COALESCE(SUM(points),0) FROM competition_challenges WHERE competition_id=? AND status=?`, c.ID, model.ChallengeSolved).Scan(&score)
	c.ChallengeCount, c.SolvedCount, c.Score = count, solved, score
	return nil
}

func (s *Store) CreateCompetition(c *model.Competition, apiToken string) error {
	if c.ID == "" {
		c.ID = id.New()
	}
	if c.Status == "" {
		c.Status = model.CompetitionReady
	}
	if c.TokenHeader == "" {
		c.TokenHeader = "Authorization"
	}
	if c.TokenPrefix == "" && (c.TokenHeader == "" || strings.EqualFold(c.TokenHeader, "Authorization")) {
		c.TokenPrefix = "Bearer"
	}
	if c.SubmitMethod == "" {
		c.SubmitMethod = "POST"
	}
	if c.SubmitContentType == "" {
		c.SubmitContentType = "application/json"
	}
	if c.VPNStatus == "" {
		c.VPNStatus = model.VPNStopped
	}
	c.CreatedAt = time.Now().UTC()
	c.UpdatedAt = c.CreatedAt
	enc := s.box.Encrypt(apiToken)
	if apiToken == "" {
		enc = ""
	}
	c.APITokenSet = apiToken != ""
	connected := ""
	if c.VPNConnectedAt != nil && !c.VPNConnectedAt.IsZero() {
		connected = c.VPNConnectedAt.UTC().Format(time.RFC3339Nano)
	}
	return s.exec(`INSERT INTO competitions(id,name,platform,project_id,api_base,api_token_enc,token_header,token_prefix,
		list_path,start_path,submit_path,submit_method,submit_content_type,submit_body,submit_success_field,submit_success_value,
		flag_format,guide_text,status,vpn_profile_id,vpn_status,vpn_remote,vpn_cidr,vpn_connected_at,vpn_last_error,
		created_by,created_at,updated_at)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		c.ID, c.Name, c.Platform, c.ProjectID, c.APIBase, enc, c.TokenHeader, c.TokenPrefix,
		c.ListPath, c.StartPath, c.SubmitPath, c.SubmitMethod, c.SubmitContentType, c.SubmitBody,
		c.SubmitSuccessField, c.SubmitSuccessValue, c.FlagFormat, c.GuideText, c.Status,
		c.VPNProfileID, c.VPNStatus, c.VPNRemote, c.VPNCIDR, connected, c.VPNLastError,
		c.CreatedBy, c.CreatedAt.Format(time.RFC3339Nano), c.UpdatedAt.Format(time.RFC3339Nano))
}

func (s *Store) UpdateCompetition(c *model.Competition) error {
	c.UpdatedAt = time.Now().UTC()
	connected := ""
	if c.VPNConnectedAt != nil && !c.VPNConnectedAt.IsZero() {
		connected = c.VPNConnectedAt.UTC().Format(time.RFC3339Nano)
	}
	return s.exec(`UPDATE competitions SET name=?,platform=?,project_id=?,api_base=?,token_header=?,token_prefix=?,
		list_path=?,start_path=?,submit_path=?,submit_method=?,submit_content_type=?,submit_body=?,
		submit_success_field=?,submit_success_value=?,flag_format=?,guide_text=?,status=?,
		vpn_profile_id=?,vpn_status=?,vpn_remote=?,vpn_cidr=?,vpn_connected_at=?,vpn_last_error=?,updated_at=? WHERE id=?`,
		c.Name, c.Platform, c.ProjectID, c.APIBase, c.TokenHeader, c.TokenPrefix,
		c.ListPath, c.StartPath, c.SubmitPath, c.SubmitMethod, c.SubmitContentType, c.SubmitBody,
		c.SubmitSuccessField, c.SubmitSuccessValue, c.FlagFormat, c.GuideText, c.Status,
		c.VPNProfileID, c.VPNStatus, c.VPNRemote, c.VPNCIDR, connected, c.VPNLastError,
		c.UpdatedAt.Format(time.RFC3339Nano), c.ID)
}

func (s *Store) SetCompetitionToken(competitionID, token string) error {
	enc := s.box.Encrypt(token)
	if token == "" {
		enc = ""
	}
	return s.exec(`UPDATE competitions SET api_token_enc=?,updated_at=? WHERE id=?`,
		enc, now(), competitionID)
}

func (s *Store) SetCompetitionVPNStatus(competitionID, status, remote, cidr, lastError string, connectedAt *time.Time) error {
	connected := ""
	if connectedAt != nil && !connectedAt.IsZero() {
		connected = connectedAt.UTC().Format(time.RFC3339Nano)
	}
	return s.exec(`UPDATE competitions SET vpn_status=?,vpn_remote=?,vpn_cidr=?,vpn_last_error=?,vpn_connected_at=?,updated_at=? WHERE id=?`,
		status, remote, cidr, lastError, connected, now(), competitionID)
}

func (s *Store) ListCompetitions() ([]*model.Competition, error) {
	rows, err := s.db.Query(competitionSelect + ` ORDER BY c.updated_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*model.Competition{}
	for rows.Next() {
		c, err := scanCompetition(rows)
		if err != nil {
			return nil, err
		}
		_ = fillCompetitionCounts(s, c)
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *Store) GetCompetition(competitionID string) (*model.Competition, error) {
	rows, err := s.db.Query(competitionSelect+` WHERE c.id=?`, competitionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	if rows.Next() {
		c, err := scanCompetition(rows)
		if err != nil {
			return nil, err
		}
		_ = fillCompetitionCounts(s, c)
		return c, nil
	}
	return nil, ErrNotFound
}

func (s *Store) GetCompetitionSecret(competitionID string) (*model.CompetitionSecret, error) {
	row := s.queryRow(`SELECT c.id,c.name,c.platform,c.project_id,COALESCE(p.name,''),c.api_base,c.api_token_enc,
		c.token_header,c.token_prefix,c.list_path,c.start_path,c.submit_path,c.submit_method,c.submit_content_type,
		c.submit_body,c.submit_success_field,c.submit_success_value,c.flag_format,c.guide_text,c.status,
		c.vpn_profile_id,c.vpn_status,c.vpn_remote,c.vpn_cidr,c.vpn_connected_at,c.vpn_last_error,
		c.created_by,c.created_at,c.updated_at
		FROM competitions c LEFT JOIN projects p ON p.id=c.project_id WHERE c.id=?`, competitionID)
	var c model.CompetitionSecret
	var tokenEnc, vpnConnected, created, updated string
	if err := row.Scan(&c.ID, &c.Name, &c.Platform, &c.ProjectID, &c.ProjectName, &c.APIBase, &tokenEnc,
		&c.TokenHeader, &c.TokenPrefix, &c.ListPath, &c.StartPath, &c.SubmitPath, &c.SubmitMethod, &c.SubmitContentType,
		&c.SubmitBody, &c.SubmitSuccessField, &c.SubmitSuccessValue, &c.FlagFormat, &c.GuideText, &c.Status,
		&c.VPNProfileID, &c.VPNStatus, &c.VPNRemote, &c.VPNCIDR, &vpnConnected, &c.VPNLastError,
		&c.CreatedBy, &created, &updated); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	c.APITokenSet = tokenEnc != ""
	c.APIToken = s.box.Decrypt(tokenEnc)
	c.CreatedAt = ts(created)
	c.UpdatedAt = ts(updated)
	if vpnConnected != "" {
		c.VPNConnectedAt = timePtr(ts(vpnConnected))
	}
	_ = fillCompetitionCounts(s, &c.Competition)
	return &c, nil
}

func (s *Store) GetCompetitionByProject(projectID string) (*model.Competition, error) {
	rows, err := s.db.Query(competitionSelect+` WHERE c.project_id=? ORDER BY c.updated_at DESC LIMIT 1`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	if rows.Next() {
		return scanCompetition(rows)
	}
	return nil, ErrNotFound
}

func (s *Store) DeleteCompetition(competitionID string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, q := range []string{
		"DELETE FROM competition_submissions WHERE competition_id=?",
		"DELETE FROM competition_challenges WHERE competition_id=?",
		"DELETE FROM vpn_profiles WHERE competition_id=?",
		"DELETE FROM competitions WHERE id=?",
	} {
		if _, err := tx.Exec(q, competitionID); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// ---------------- VPN ----------------

const vpnSelect = `SELECT id,competition_id,name,remote_host,remote_port,protocol,cidr,config_enc,credentials_enc,status,last_error,connected_at,created_at,updated_at FROM vpn_profiles`

func scanVPN(rows *sql.Rows) (*model.VPNProfile, error) {
	var v model.VPNProfile
	var configEnc, credentialsEnc, connected, created, updated string
	if err := rows.Scan(&v.ID, &v.CompetitionID, &v.Name, &v.RemoteHost, &v.RemotePort, &v.Protocol, &v.CIDR,
		&configEnc, &credentialsEnc, &v.Status, &v.LastError, &connected, &created, &updated); err != nil {
		return nil, err
	}
	v.HasConfig = configEnc != ""
	if connected != "" {
		v.ConnectedAt = timePtr(ts(connected))
	}
	v.CreatedAt = ts(created)
	v.UpdatedAt = ts(updated)
	_ = credentialsEnc
	return &v, nil
}

func (s *Store) CreateVPNProfile(v *model.VPNProfile, config, username, password string) error {
	if v.ID == "" {
		v.ID = id.New()
	}
	if v.Status == "" {
		v.Status = model.VPNStopped
	}
	v.CreatedAt = time.Now().UTC()
	v.UpdatedAt = v.CreatedAt
	cfg := s.box.Encrypt(config)
	creds := s.box.Encrypt(username + "\x00" + password)
	return s.exec(`INSERT INTO vpn_profiles(id,competition_id,name,remote_host,remote_port,protocol,cidr,config_enc,credentials_enc,status,last_error,connected_at,created_at,updated_at)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		v.ID, v.CompetitionID, v.Name, v.RemoteHost, v.RemotePort, v.Protocol, v.CIDR, cfg, creds,
		v.Status, v.LastError, "", v.CreatedAt.Format(time.RFC3339Nano), v.UpdatedAt.Format(time.RFC3339Nano))
}

func (s *Store) UpdateVPNStatus(vpnID, status, lastError string, connectedAt *time.Time) error {
	connected := ""
	if connectedAt != nil && !connectedAt.IsZero() {
		connected = connectedAt.UTC().Format(time.RFC3339Nano)
	}
	return s.exec(`UPDATE vpn_profiles SET status=?,last_error=?,connected_at=?,updated_at=? WHERE id=?`,
		status, lastError, connected, now(), vpnID)
}

func (s *Store) GetVPNProfile(vpnID string) (*model.VPNProfile, error) {
	rows, err := s.db.Query(vpnSelect+` WHERE id=?`, vpnID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	if rows.Next() {
		return scanVPN(rows)
	}
	return nil, ErrNotFound
}

func (s *Store) GetVPNProfileByCompetition(competitionID string) (*model.VPNProfile, error) {
	rows, err := s.db.Query(vpnSelect+` WHERE competition_id=? ORDER BY updated_at DESC LIMIT 1`, competitionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	if rows.Next() {
		return scanVPN(rows)
	}
	return nil, ErrNotFound
}

func (s *Store) GetVPNConfig(vpnID string) (string, string, string) {
	row := s.queryRow(`SELECT config_enc,credentials_enc FROM vpn_profiles WHERE id=?`, vpnID)
	var cfgEnc, credsEnc string
	if err := row.Scan(&cfgEnc, &credsEnc); err != nil {
		return "", "", ""
	}
	creds := s.box.Decrypt(credsEnc)
	user, pass := "", ""
	if idx := indexByte(creds, 0); idx >= 0 {
		user, pass = creds[:idx], creds[idx+1:]
	}
	return s.box.Decrypt(cfgEnc), user, pass
}

func indexByte(s string, b byte) int {
	for i := 0; i < len(s); i++ {
		if s[i] == b {
			return i
		}
	}
	return -1
}

func (s *Store) ResetRunningVPNStatuses() {
	_ = s.exec(`UPDATE vpn_profiles SET status=?,last_error=? WHERE status IN (?,?)`, model.VPNStopped, "平台重启，VPN 连接已断开", model.VPNRunning, model.VPNStarting)
	_ = s.exec(`UPDATE competitions SET vpn_status=?,vpn_last_error=?,vpn_connected_at='' WHERE vpn_status IN (?,?)`, model.VPNStopped, "平台重启，VPN 连接已断开", model.VPNRunning, model.VPNStarting)
}

// ---------------- 题目 ----------------

const challengeSelect = `SELECT id,competition_id,external_id,title,category,difficulty,points,flag_count,correct_flag_count,description,target,flag_format,status,container_id,task_id,project_id,flag_preview,last_error,created_at,updated_at FROM competition_challenges`

func scanChallenge(rows *sql.Rows) (*model.CompetitionChallenge, error) {
	var c model.CompetitionChallenge
	var created, updated string
	if err := rows.Scan(&c.ID, &c.CompetitionID, &c.ExternalID, &c.Title, &c.Category, &c.Difficulty, &c.Points,
		&c.FlagCount, &c.AcceptedFlags, &c.Description, &c.Target, &c.FlagFormat, &c.Status, &c.ContainerID, &c.TaskID, &c.ProjectID,
		&c.FlagPreview, &c.LastError, &created, &updated); err != nil {
		return nil, err
	}
	c.CreatedAt = ts(created)
	c.UpdatedAt = ts(updated)
	return &c, nil
}

func (s *Store) UpsertChallenge(c *model.CompetitionChallenge) error {
	if c.ID == "" {
		c.ID = id.New()
	}
	if c.ExternalID == "" {
		c.ExternalID = "manual-" + c.ID
	}
	if c.Status == "" {
		c.Status = model.ChallengeImported
	}
	if c.FlagCount <= 0 {
		c.FlagCount = 1
	}
	if c.CreatedAt.IsZero() {
		c.CreatedAt = time.Now().UTC()
	}
	c.UpdatedAt = time.Now().UTC()
	return s.exec(`INSERT INTO competition_challenges(id,competition_id,external_id,title,category,difficulty,points,flag_count,correct_flag_count,description,target,flag_format,status,container_id,task_id,project_id,flag_preview,last_error,created_at,updated_at)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(competition_id,external_id) DO UPDATE SET
			title=excluded.title,category=excluded.category,difficulty=excluded.difficulty,points=excluded.points,
			flag_count=CASE WHEN excluded.flag_count>0 THEN excluded.flag_count ELSE competition_challenges.flag_count END,
			correct_flag_count=CASE WHEN excluded.correct_flag_count>competition_challenges.correct_flag_count THEN excluded.correct_flag_count ELSE competition_challenges.correct_flag_count END,
			description=CASE WHEN excluded.description<>'' THEN excluded.description ELSE competition_challenges.description END,
			target=CASE WHEN excluded.target<>'' THEN excluded.target ELSE competition_challenges.target END,
			status=CASE
				WHEN competition_challenges.status='solved' THEN 'solved'
				WHEN excluded.status='solved' THEN 'solved'
				WHEN competition_challenges.status='solving' AND excluded.status <> 'imported' THEN 'solving'
				ELSE excluded.status END,
			flag_format=CASE WHEN excluded.flag_format<>'' THEN excluded.flag_format ELSE competition_challenges.flag_format END,
			container_id=CASE WHEN excluded.container_id<>'' THEN excluded.container_id ELSE competition_challenges.container_id END,
			last_error=excluded.last_error,updated_at=excluded.updated_at`,
		c.ID, c.CompetitionID, c.ExternalID, c.Title, c.Category, c.Difficulty, c.Points, c.FlagCount, c.AcceptedFlags, c.Description,
		c.Target, c.FlagFormat, c.Status, c.ContainerID, c.TaskID, c.ProjectID, c.FlagPreview, c.LastError,
		c.CreatedAt.Format(time.RFC3339Nano), c.UpdatedAt.Format(time.RFC3339Nano))
}

func (s *Store) ListChallenges(competitionID string) ([]*model.CompetitionChallenge, error) {
	rows, err := s.db.Query(challengeSelect+` WHERE competition_id=? ORDER BY points DESC,title`, competitionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*model.CompetitionChallenge{}
	for rows.Next() {
		c, err := scanChallenge(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *Store) GetChallengeByExternal(competitionID, externalID string) (*model.CompetitionChallenge, error) {
	rows, err := s.db.Query(challengeSelect+` WHERE competition_id=? AND external_id=?`, competitionID, externalID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	if rows.Next() {
		return scanChallenge(rows)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return nil, ErrNotFound
}

func (s *Store) GetChallenge(challengeID string) (*model.CompetitionChallenge, error) {
	rows, err := s.db.Query(challengeSelect+` WHERE id=?`, challengeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	if rows.Next() {
		return scanChallenge(rows)
	}
	return nil, ErrNotFound
}

func (s *Store) UpdateChallenge(c *model.CompetitionChallenge) error {
	c.UpdatedAt = time.Now().UTC()
	return s.exec(`UPDATE competition_challenges SET title=?,category=?,difficulty=?,points=?,flag_count=?,correct_flag_count=?,description=?,target=?,flag_format=?,
		status=?,container_id=?,task_id=?,project_id=?,flag_preview=?,last_error=?,updated_at=? WHERE id=?`,
		c.Title, c.Category, c.Difficulty, c.Points, c.FlagCount, c.AcceptedFlags, c.Description, c.Target, c.FlagFormat,
		c.Status, c.ContainerID, c.TaskID, c.ProjectID, c.FlagPreview, c.LastError,
		c.UpdatedAt.Format(time.RFC3339Nano), c.ID)
}

func (s *Store) SetChallengeTask(challengeID, taskID, status string) error {
	return s.exec(`UPDATE competition_challenges SET task_id=?,status=?,updated_at=? WHERE id=?`, taskID, status, now(), challengeID)
}

func (s *Store) SetChallengeTarget(challengeID, target, containerID, status, lastError string) error {
	return s.exec(`UPDATE competition_challenges SET target=?,container_id=?,status=?,last_error=?,updated_at=? WHERE id=?`,
		target, containerID, status, lastError, now(), challengeID)
}

// SetChallengeDescription persists extra entry points appended at start time.
func (s *Store) SetChallengeDescription(challengeID, description string) error {
	return s.exec(`UPDATE competition_challenges SET description=?,updated_at=? WHERE id=?`, description, now(), challengeID)
}

func (s *Store) SetChallengeFlagProgress(challengeID string, correct, total int) error {
	if total <= 0 && correct <= 0 {
		return nil
	}
	return s.exec(`UPDATE competition_challenges SET correct_flag_count=CASE WHEN ?>correct_flag_count THEN ? ELSE correct_flag_count END,
		flag_count=CASE WHEN ?>0 THEN ? ELSE flag_count END,updated_at=? WHERE id=?`,
		correct, correct, total, total, now(), challengeID)
}

func (s *Store) SetChallengeSolved(challengeID, preview string) error {
	return s.exec(`UPDATE competition_challenges SET status=?,flag_preview=?,last_error='',correct_flag_count=CASE WHEN flag_count>0 THEN flag_count ELSE correct_flag_count END,updated_at=? WHERE id=?`,
		model.ChallengeSolved, preview, now(), challengeID)
}

// ---------------- 提交 ----------------

func (s *Store) CreateSubmission(sub *model.CompetitionSubmission) error {
	if sub.ID == "" {
		sub.ID = id.New()
	}
	sub.CreatedAt = time.Now().UTC()
	return s.exec(`INSERT INTO competition_submissions(id,competition_id,challenge_id,flag_preview,flag_hash,verdict,message,http_status,created_at)
		VALUES(?,?,?,?,?,?,?,?,?)`,
		sub.ID, sub.CompetitionID, sub.ChallengeID, sub.FlagPreview, sub.FlagHash, sub.Verdict,
		sub.Message, sub.HTTPStatus, sub.CreatedAt.Format(time.RFC3339Nano))
}

func (s *Store) ListSubmissions(challengeID string, limit int) ([]*model.CompetitionSubmission, error) {
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	rows, err := s.db.Query(`SELECT id,competition_id,challenge_id,flag_preview,flag_hash,verdict,message,http_status,created_at
		FROM competition_submissions WHERE challenge_id=? ORDER BY created_at DESC LIMIT ?`, challengeID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*model.CompetitionSubmission{}
	for rows.Next() {
		var sub model.CompetitionSubmission
		var created string
		if err := rows.Scan(&sub.ID, &sub.CompetitionID, &sub.ChallengeID, &sub.FlagPreview, &sub.FlagHash,
			&sub.Verdict, &sub.Message, &sub.HTTPStatus, &created); err != nil {
			return nil, err
		}
		sub.CreatedAt = ts(created)
		out = append(out, &sub)
	}
	return out, rows.Err()
}

// ---------------- 聊天附件 ----------------

func (s *Store) CreateChatAttachment(a *model.ChatAttachment) error {
	if a.ID == "" {
		a.ID = id.New()
	}
	a.CreatedAt = time.Now().UTC()
	return s.exec(`INSERT INTO chat_attachments(id,conversation_id,name,kind,content,created_at) VALUES(?,?,?,?,?,?)`,
		a.ID, a.ConversationID, a.Name, a.Kind, a.Content, a.CreatedAt.Format(time.RFC3339Nano))
}

func (s *Store) GetChatAttachment(attachmentID string) (*model.ChatAttachment, error) {
	row := s.queryRow(`SELECT id,conversation_id,name,kind,content,created_at FROM chat_attachments WHERE id=?`, attachmentID)
	var a model.ChatAttachment
	var created string
	if err := row.Scan(&a.ID, &a.ConversationID, &a.Name, &a.Kind, &a.Content, &created); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	a.CreatedAt = ts(created)
	return &a, nil
}

func (s *Store) ListChatAttachments(conversationID string) ([]*model.ChatAttachment, error) {
	rows, err := s.db.Query(`SELECT id,conversation_id,name,kind,content,created_at FROM chat_attachments WHERE conversation_id=? ORDER BY created_at DESC LIMIT 50`, conversationID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*model.ChatAttachment{}
	for rows.Next() {
		var a model.ChatAttachment
		var created string
		if err := rows.Scan(&a.ID, &a.ConversationID, &a.Name, &a.Kind, &a.Content, &created); err != nil {
			return nil, err
		}
		a.CreatedAt = ts(created)
		out = append(out, &a)
	}
	return out, rows.Err()
}
