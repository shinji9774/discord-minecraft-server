// Package ecsfake は ECS の RunTask・DescribeTasks・StopTask を再現する HTTP fake である。
package ecsfake

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"
)

const (
	targetPrefix = "AmazonEC2ContainerServiceV20141113."
	contentType  = "application/x-amz-json-1.1"

	statusRunning            = "RUNNING"
	statusStopped            = "STOPPED"
	failureMissing           = "MISSING"
	attachmentTypeENI        = "ElasticNetworkInterface"
	detailNetworkInterfaceID = "networkInterfaceId"

	// FailureReasonCapacity は Spot の空き不足で RunTask の failures に入る理由の再現である
	// （実機の文言は Task 21 で確かめる）。
	FailureReasonCapacity = "Capacity is unavailable at this time. Please try again later or in a different availability zone"
)

// TaskARN は n 番目に起動したタスクの ARN である。
func TaskARN(n int) string {
	return fmt.Sprintf("arn:aws:ecs:ap-northeast-1:000000000000:task/minecraft/%d", n)
}

// NetworkInterfaceID は n 番目に起動したタスクの ENI の ID である。
func NetworkInterfaceID(n int) string {
	return fmt.Sprintf("eni-fake-%d", n)
}

// RunTaskRequest は受け取った RunTask の要点である。
type RunTaskRequest struct {
	Cluster           string
	TaskDefinition    string
	LaunchType        string
	Count             int
	CapacityProviders []string
	Subnets           []string
	SecurityGroups    []string
	AssignPublicIP    string
}

// StopTaskRequest は受け取った StopTask である。
type StopTaskRequest struct {
	Cluster string
	Task    string
	Reason  string
}

// Task は fake が持つタスクの様子である。
type Task struct {
	LastStatus         string
	DesiredStatus      string
	NetworkInterfaceID string
	StoppedAt          time.Time
	HealthStatus       string
}

type Server struct {
	mu           sync.Mutex
	launched     int
	tasks        map[string]Task
	runs         []RunTaskRequest
	stops        []StopTaskRequest
	rejectReason string
}

func New() *Server {
	return &Server{tasks: map[string]Task{}}
}

// RejectPlacement は以降の RunTask を、reason を理由とする failures で失敗させる。
func (s *Server) RejectPlacement(reason string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.rejectReason = reason
}

// SetTask はタスクの様子を置き換える（停止の再現などに使う）。
func (s *Server) SetTask(taskARN string, task Task) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tasks[taskARN] = task
}

func (s *Server) RunTaskRequests() []RunTaskRequest {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]RunTaskRequest(nil), s.runs...)
}

func (s *Server) StopTaskRequests() []StopTaskRequest {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]StopTaskRequest(nil), s.stops...)
}

func (s *Server) Reset() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.launched = 0
	s.tasks = map[string]Task{}
	s.runs = nil
	s.stops = nil
	s.rejectReason = ""
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch strings.TrimPrefix(r.Header.Get("X-Amz-Target"), targetPrefix) {
	case "RunTask":
		s.runTask(w, r)
	case "DescribeTasks":
		s.describeTasks(w, r)
	case "StopTask":
		s.stopTask(w, r)
	default:
		writeError(w, "UnknownOperationException", "unsupported operation")
	}
}

type runTaskInput struct {
	Cluster                  string `json:"cluster"`
	TaskDefinition           string `json:"taskDefinition"`
	LaunchType               string `json:"launchType"`
	Count                    int    `json:"count"`
	CapacityProviderStrategy []struct {
		CapacityProvider string `json:"capacityProvider"`
	} `json:"capacityProviderStrategy"`
	NetworkConfiguration struct {
		AwsvpcConfiguration struct {
			Subnets        []string `json:"subnets"`
			SecurityGroups []string `json:"securityGroups"`
			AssignPublicIP string   `json:"assignPublicIp"`
		} `json:"awsvpcConfiguration"`
	} `json:"networkConfiguration"`
}

type describeTasksInput struct {
	Cluster string   `json:"cluster"`
	Tasks   []string `json:"tasks"`
}

type stopTaskInput struct {
	Cluster string `json:"cluster"`
	Task    string `json:"task"`
	Reason  string `json:"reason"`
}

type wireTask struct {
	TaskARN       string           `json:"taskArn"`
	LastStatus    string           `json:"lastStatus"`
	DesiredStatus string           `json:"desiredStatus"`
	StoppedAt     *float64         `json:"stoppedAt,omitempty"`
	HealthStatus  string           `json:"healthStatus,omitempty"`
	Attachments   []wireAttachment `json:"attachments,omitempty"`
}

type wireAttachment struct {
	Type    string       `json:"type"`
	Details []wireDetail `json:"details"`
}

type wireDetail struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

type wireFailure struct {
	ARN    string `json:"arn,omitempty"`
	Reason string `json:"reason"`
}

func (s *Server) runTask(w http.ResponseWriter, r *http.Request) {
	var in runTaskInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeError(w, "ClientException", err.Error())
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.runs = append(s.runs, toRunTaskRequest(in))
	if s.rejectReason != "" {
		writeJSON(w, map[string]any{"tasks": []wireTask{}, "failures": []wireFailure{{Reason: s.rejectReason}}})
		return
	}
	s.launched++
	taskARN := TaskARN(s.launched)
	task := Task{LastStatus: statusRunning, DesiredStatus: statusRunning, NetworkInterfaceID: NetworkInterfaceID(s.launched)}
	s.tasks[taskARN] = task
	writeJSON(w, map[string]any{"tasks": []wireTask{toWire(taskARN, task)}, "failures": []wireFailure{}})
}

func (s *Server) describeTasks(w http.ResponseWriter, r *http.Request) {
	var in describeTasksInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeError(w, "ClientException", err.Error())
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tasks := []wireTask{}
	failures := []wireFailure{}
	for _, taskARN := range in.Tasks {
		task, ok := s.tasks[taskARN]
		if !ok {
			failures = append(failures, wireFailure{ARN: taskARN, Reason: failureMissing})
			continue
		}
		tasks = append(tasks, toWire(taskARN, task))
	}
	writeJSON(w, map[string]any{"tasks": tasks, "failures": failures})
}

func (s *Server) stopTask(w http.ResponseWriter, r *http.Request) {
	var in stopTaskInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeError(w, "ClientException", err.Error())
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stops = append(s.stops, StopTaskRequest{Cluster: in.Cluster, Task: in.Task, Reason: in.Reason})
	task, ok := s.tasks[in.Task]
	if !ok {
		writeError(w, "InvalidParameterException", "The referenced task was not found.")
		return
	}
	task.DesiredStatus = statusStopped
	s.tasks[in.Task] = task
	writeJSON(w, map[string]any{"task": toWire(in.Task, task)})
}

func toRunTaskRequest(in runTaskInput) RunTaskRequest {
	var providers []string
	for _, item := range in.CapacityProviderStrategy {
		providers = append(providers, item.CapacityProvider)
	}
	vpc := in.NetworkConfiguration.AwsvpcConfiguration
	return RunTaskRequest{
		Cluster:           in.Cluster,
		TaskDefinition:    in.TaskDefinition,
		LaunchType:        in.LaunchType,
		Count:             in.Count,
		CapacityProviders: providers,
		Subnets:           vpc.Subnets,
		SecurityGroups:    vpc.SecurityGroups,
		AssignPublicIP:    vpc.AssignPublicIP,
	}
}

func toWire(taskARN string, task Task) wireTask {
	wire := wireTask{TaskARN: taskARN, LastStatus: task.LastStatus, DesiredStatus: task.DesiredStatus, HealthStatus: task.HealthStatus}
	if !task.StoppedAt.IsZero() {
		stoppedAt := float64(task.StoppedAt.Unix())
		wire.StoppedAt = &stoppedAt
	}
	if task.NetworkInterfaceID != "" {
		wire.Attachments = []wireAttachment{{
			Type:    attachmentTypeENI,
			Details: []wireDetail{{Name: detailNetworkInterfaceID, Value: task.NetworkInterfaceID}},
		}}
	}
	return wire
}

func writeJSON(w http.ResponseWriter, body any) {
	w.Header().Set("Content-Type", contentType)
	_ = json.NewEncoder(w).Encode(body)
}

func writeError(w http.ResponseWriter, code, message string) {
	w.Header().Set("Content-Type", contentType)
	w.WriteHeader(http.StatusBadRequest)
	_ = json.NewEncoder(w).Encode(map[string]string{"__type": code, "message": message})
}
