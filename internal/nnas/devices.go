package nnas

import (
	"encoding/xml"
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"openpak/nn-account/internal/miicore"
	"openpak/nn-account/internal/store"
)

// handleDevices echoes the console-identifying headers back as the device
// list (upstream GET /@me/devices: consoles self-identify; the server does
// not persist advertised attributes — ported behavior).
func (s *Server) handleDevices(w http.ResponseWriter, r *http.Request, pnid *store.PNID) {
	deviceID := r.Header.Get("X-Nintendo-Device-ID")
	acceptLanguage := r.Header.Get("Accept-Language")
	platformID := r.Header.Get("X-Nintendo-Platform-ID")
	region := r.Header.Get("X-Nintendo-Region")
	serial := r.Header.Get("X-Nintendo-Serial-Number")
	systemVersion := r.Header.Get("X-Nintendo-System-Version")

	if deviceID == "" || acceptLanguage == "" || platformID == "" || region == "" || serial == "" || systemVersion == "" {
		writeXMLErr(w, http.StatusBadRequest, "Bad Request", "1600", "Unable to process request")
		return
	}
	setNintendoHeaders(w)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(`<devices><device><device_id>` + escapeXML(deviceID) +
		`</device_id><language>` + escapeXML(acceptLanguage) +
		`</language><updated>` + time.Now().UTC().Format("2006-01-02T15:04:05") +
		`</updated><pid>` + strconv.FormatInt(pnid.PID, 10) +
		`</pid><platform_id>` + escapeXML(platformID) +
		`</platform_id><region>` + escapeXML(region) +
		`</region><serial_number>` + escapeXML(serial) +
		`</serial_number><status>ACTIVE</status><system_version>` + escapeXML(systemVersion) +
		`</system_version><type>RETAIL</type><updated_by>USER</updated_by></device></devices>`))
}

// handlePostDevices ports POST /@me/devices: the same person as @me/profile.
func (s *Server) handlePostDevices(w http.ResponseWriter, r *http.Request, pnid *store.PNID) {
	s.handleProfile(w, r, pnid)
}

// handleDevicesOwner ports GET /@me/devices/owner (same as profile).
func (s *Server) handleDevicesOwner(w http.ResponseWriter, r *http.Request, pnid *store.PNID) {
	s.handleProfile(w, r, pnid)
}

// handleDevicesStatus ports GET /@me/devices/status.
func (s *Server) handleDevicesStatus(w http.ResponseWriter, _ *http.Request, _ *store.PNID) {
	setNintendoHeaders(w)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(`<devices><device><status>ACTIVE</status></device></devices>`))
}

// handleInactivateDevice ports PUT /@me/devices/@current/inactivate: an
// empty 200 with standard headers (upstream behavior).
func (s *Server) handleInactivateDevice(w http.ResponseWriter, _ *http.Request, _ *store.PNID) {
	setNintendoHeaders(w)
	w.WriteHeader(http.StatusOK)
}

// handleSetPrimaryMii ports PUT /@me/miis/@primary: persists Mii data on the
// adapter's PNID record (Nintendo-specific profile asset, PRD §5).
func (s *Server) handleSetPrimaryMii(w http.ResponseWriter, r *http.Request, pnid *store.PNID) {
	miiName, miiData := parseMiiBody(r)
	if miiName == "" || miiData == "" {
		writeXMLErr(w, http.StatusBadRequest, "Bad Request", "1600", "Unable to process request")
		return
	}
	// The Mii belongs to the account: it goes to the core, where the Wii and the
	// Switch read it too. Only if the core cannot take it does it stay in pnids.
	if !miicore.Save(r.Context(), s.core, s.pool, pnid.PID, pnid.AccountID, miiData) {
		log.Printf("[PUT] /v1/api/people/@me/miis/@primary: pid %d: Mii kept locally, core did not take it", pnid.PID)
	}
	if err := store.UpdatePNIDMiiName(r.Context(), s.pool, pnid.PID, miiName); err != nil {
		writeXMLErr(w, http.StatusInternalServerError, "", "1600", "Unable to process request")
		return
	}
	setNintendoHeaders(w)
	w.WriteHeader(http.StatusOK)
}

// parseMiiBody reads the console's XML body <mii><name/><primary/><data/></mii>
// (upstream request.body.mii); flat mii.name/mii.data form fields are kept for tooling.
func parseMiiBody(r *http.Request) (name, data string) {
	if strings.Contains(r.Header.Get("Content-Type"), "xml") || r.Header.Get("Content-Type") == "" {
		var m struct {
			Name string `xml:"name"`
			Data string `xml:"data"`
		}
		body, _ := io.ReadAll(io.LimitReader(r.Body, 1<<16))
		if xml.Unmarshal(body, &m) == nil && m.Name != "" {
			return m.Name, strings.Join(strings.Fields(m.Data), "")
		}
	}
	return r.FormValue("mii.name"), r.FormValue("mii.data")
}

// handleDeletion ports POST /@me/deletion: delegates to the core's
// RequestAccountDeletion (access disabled immediately; FR-8 stage one).
func (s *Server) handleDeletion(w http.ResponseWriter, r *http.Request, pnid *store.PNID) {
	if err := s.core.RequestAccountDeletion(r.Context(), pnid.AccountID); err != nil {
		writeXMLErr(w, http.StatusInternalServerError, "", "1600", "Unable to process request")
		return
	}
	// Revoke all local tokens for this PID (event loop will also catch it).
	_ = store.RevokeTokensForPID(r.Context(), s.pool, pnid.PID)
	setNintendoHeaders(w)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(`<person><pid>` + strconv.FormatInt(pnid.PID, 10) + `</pid></person>`))
}

// NNID Settings probes mapped_ids before sign-in. Missing IDs still need a
// mapped_id element in their original position, with an empty out_id.
func (s *Server) handleMappedIDs(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	from, to, input := q.Get("input_type"), q.Get("output_type"), q.Get("input")
	if from == "" || to == "" || input == "" {
		writeXMLErr(w, http.StatusBadRequest, "Bad Request", "1600", "Unable to process request")
		return
	}
	var names, inputs []string
	var pids []int64
	for id := range strings.SplitSeq(input, ",") {
		if id == "" {
			continue
		}
		switch from {
		case "user_id":
			id = strings.ToLower(id)
			names = append(names, id)
		case "pid":
			if pid, err := strconv.ParseInt(id, 10, 64); err == nil {
				pids = append(pids, pid)
			}
		}
		inputs = append(inputs, id)
	}
	var matches []store.PNIDName
	if (len(names) > 0 || len(pids) > 0) && (to == "pid" || to == "user_id") {
		var err error
		matches, err = store.LookupPNIDNames(r.Context(), s.pool, names, pids)
		if err != nil {
			writeXMLErr(w, http.StatusInternalServerError, "", "0001", "Lookup failed")
			return
		}
	}
	setNintendoHeaders(w)
	_, _ = io.WriteString(w, xml.Header)
	_ = xml.NewEncoder(w).Encode(mappedIDs(from, to, inputs, matches))
}

type mapping struct {
	In  string `xml:"in_id"`
	Out string `xml:"out_id"`
}

type mappingList struct {
	XMLName xml.Name  `xml:"mapped_ids"`
	Items   []mapping `xml:"mapped_id"`
}

func mappedIDs(from, to string, inputs []string, matches []store.PNIDName) mappingList {
	outputs := make(map[string]string, len(matches))
	for _, m := range matches {
		pid := strconv.FormatInt(m.PID, 10)
		key, value := pid, pid
		if from == "user_id" {
			key = strings.ToLower(m.Username)
		}
		if to == "user_id" {
			value = m.Username
		}
		outputs[key] = value
	}
	result := mappingList{Items: make([]mapping, 0, len(inputs))}
	for _, id := range inputs {
		key := id
		if from == "pid" {
			if n, err := strconv.ParseInt(id, 10, 64); err == nil {
				key = strconv.FormatInt(n, 10)
			}
		}
		result.Items = append(result.Items, mapping{In: id, Out: outputs[key]})
	}
	return result
}

// handleDeviceStatus ports GET /v1/api/devices/@current/status. Its use is unknown upstream too; an empty
// device element lets the console's NNID link carry on (a 404 here is error 102-2534).
func (s *Server) handleDeviceStatus(w http.ResponseWriter, _ *http.Request) {
	setNintendoHeaders(w)
	_, _ = w.Write([]byte(`<?xml version="1.0"?><device></device>`))
}

func setNintendoHeaders(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "text/xml; charset=utf-8")
	w.Header().Set("Server", "Nintendo 3DS (http)")
	w.Header().Set("X-Nintendo-Date", strconv.FormatInt(time.Now().UnixMilli(), 10))
}
